#!/usr/bin/env python3
"""Release automation for cli-tools, in two phases.

main only takes pull requests, so a release is prepared on a branch and tagged after merge:

1. --bump: read a changelog entry from stdin, branch release/v<new> from origin/main, bump
   VERSION, move the entry into a new CHANGELOG.md section, commit, push and open a PR.
2. --tag: after the PR is merged with a merge commit, SSH-sign tag v<version> on that merge
   commit, check it with scripts/verify-release-signatures and push it. The tag push triggers
   .github/workflows/release.yml.

Refs are fully qualified (refs/remotes/..., refs/tags/...) so a fetched tag named like a branch
cannot shadow them.

Usage:
    echo "changelog text" | scripts/release.py --bump minor
    scripts/release.py --tag
"""

from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
from datetime import date
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
VERSION = ROOT / "VERSION"
CHANGELOG = ROOT / "CHANGELOG.md"
DEFAULT_BRANCH = "main"
UPSTREAM = f"refs/remotes/origin/{DEFAULT_BRANCH}"
UPSTREAM_REFSPEC = f"+refs/heads/{DEFAULT_BRANCH}:{UPSTREAM}"
DEFAULT_ALLOWED_SIGNERS_FILE = Path("~/.config/git/allowed_signers").expanduser()


def parse_version(text: str) -> str:
    version = text.strip()
    if not re.fullmatch(r"\d+\.\d+\.\d+", version):
        sys.exit(f"Expected semver x.y.z in VERSION, got {version!r}")
    return version


def current_version() -> str:
    return parse_version(VERSION.read_text())


def upstream_version() -> str:
    return parse_version(git("show", f"{UPSTREAM}:VERSION", capture=True))


def bump_version(version: str, bump: str) -> str:
    major, minor, patch = (int(p) for p in version.split("."))
    if bump == "major":
        return f"{major + 1}.0.0"
    if bump == "minor":
        return f"{major}.{minor + 1}.0"
    return f"{major}.{minor}.{patch + 1}"


def update_changelog(new_version: str, entry: str) -> None:
    """Insert the new section after [Unreleased], dropping whatever was under it."""
    header = f"## [{new_version}] - {date.today().isoformat()}"
    section = f"{header}\n\n{entry.strip()}\n\n"
    text = CHANGELOG.read_text()
    unreleased = re.compile(r"(## \[Unreleased\]\n)(?:.*?\n)*?(?=## \[|\Z)")
    if not unreleased.search(text):
        sys.exit("CHANGELOG.md has no '## [Unreleased]' section")
    text = unreleased.sub(lambda m: f"{m.group(1)}\n{section}", text, count=1)
    CHANGELOG.write_text(text.rstrip("\n") + "\n")


def run(*cmd: str, capture: bool = False, check: bool = True, stdin: str | None = None) -> str:
    result = subprocess.run(cmd, cwd=ROOT, check=check, text=True, input=stdin,
                            stdout=subprocess.PIPE if capture else None)
    return (result.stdout or "").strip() if capture else ""


def git(*args: str, capture: bool = False) -> str:
    return run("git", *args, capture=capture)


def ref_exists(ref: str) -> bool:
    return subprocess.run(["git", "rev-parse", "--verify", "--quiet", ref], cwd=ROOT,
                          stdout=subprocess.DEVNULL).returncode == 0


def remote_ref_exists(ref: str) -> bool:
    lines = git("ls-remote", "origin", ref, capture=True).splitlines()
    return any(line.split("\t")[1] == ref for line in lines)


def tag_exists(tag: str) -> bool:
    return ref_exists(f"refs/tags/{tag}") or remote_ref_exists(f"refs/tags/{tag}")


def describe_failure(exc: BaseException) -> str:
    if isinstance(exc, subprocess.CalledProcessError):
        return f"'{' '.join(exc.cmd)}' failed with exit code {exc.returncode}"
    if isinstance(exc, SystemExit):
        return str(exc.code)
    if isinstance(exc, KeyboardInterrupt):
        return "Interrupted"
    return f"{type(exc).__name__}: {exc}"


def switch_back(start: list[str]) -> None:
    if subprocess.run(["git", "switch", "-q", *start], cwd=ROOT).returncode != 0:
        print(f"Could not switch back, run: git switch {' '.join(start)}", file=sys.stderr)


def prepare(bump: str, entry: str) -> None:
    if git("status", "--porcelain", capture=True):
        sys.exit("Working tree is not clean, commit or stash first")
    git("fetch", "origin", UPSTREAM_REFSPEC)
    old = upstream_version()
    new = bump_version(old, bump)
    print(f"Version on {UPSTREAM}: {old} -> {new}")
    print(f"Changelog:\n{entry}\n")
    tag = f"v{new}"
    branch = f"release/{tag}"
    if ref_exists(f"refs/heads/{branch}") or remote_ref_exists(f"refs/heads/{branch}"):
        sys.exit(f"Branch {branch} already exists locally or on origin")
    if tag_exists(tag):
        sys.exit(f"Tag {tag} already exists locally or on origin")

    start_branch = run("git", "symbolic-ref", "--short", "-q", "HEAD", capture=True, check=False)
    start = ["--no-guess", start_branch] if start_branch else ["--detach", git("rev-parse", "HEAD", capture=True)]
    print(f"Creating {branch} from {UPSTREAM}")
    git("switch", "--no-track", "-c", branch, UPSTREAM)
    pushed = False
    try:
        VERSION.write_text(f"{new}\n")
        update_changelog(new, entry)
        git("add", "VERSION", "CHANGELOG.md")
        git("commit", "-S", "-m", f"Release {tag}")
        git("push", "-u", "origin", f"refs/heads/{branch}:refs/heads/{branch}")
        pushed = True
        url = run("gh", "pr", "create", "--base", DEFAULT_BRANCH, "--head", branch,
                  "--title", f"Release {tag}", "--body-file", "-", stdin=entry, capture=True)
    except BaseException as exc:
        # The tree was clean before the switch, so this only drops the release edits.
        subprocess.run(["git", "reset", "-q", "--hard"], cwd=ROOT)
        switch_back(start)
        cleanup = [f"git branch -D {branch}"]
        if pushed:
            cleanup.append(f"git push origin --delete refs/heads/{branch}")
        sys.exit(f"{describe_failure(exc)}\nClean up with:\n  " + "\n  ".join(cleanup))
    switch_back(start)
    print(f"Opened release PR: {url}")
    print("Next: merge it with a merge commit (not squash), then run scripts/release.py --tag")


def release_merge_commit(release: str) -> str:
    """Oldest commit on the first-parent line of origin/main that contains the release commit."""
    target = ""
    for commit in git("rev-list", "--first-parent", UPSTREAM, capture=True).splitlines():
        if subprocess.run(["git", "merge-base", "--is-ancestor", release, commit], cwd=ROOT).returncode != 0:
            break
        target = commit
    if not target:
        sys.exit(f"Release commit {release} is not on {UPSTREAM}")
    return target


def tag_release() -> None:
    git("fetch", "origin", "--tags", UPSTREAM_REFSPEC)
    version = upstream_version()
    tag = f"v{version}"
    tag_ref = f"refs/tags/{tag}"
    if tag_exists(tag):
        sys.exit(f"Tag {tag} already exists locally or on origin")
    release, subject = git("log", "-1", "--format=%H%x00%s", UPSTREAM, "--", "VERSION", capture=True).split("\0", 1)
    if subject != f"Release {tag}":
        sys.exit(f"Last VERSION change on {UPSTREAM} is {subject!r}, expected 'Release {tag}'. "
                 "Merge the release PR first.")
    target = release_merge_commit(release)
    print(f"Tagging {tag} on {target} (merge of release commit {release[:12]})")

    git("tag", "-s", tag, "-m", f"Release {tag}", target)
    env = dict(os.environ)
    if not env.get("ALLOWED_SIGNERS") and not env.get("ALLOWED_SIGNERS_FILE"):
        env["ALLOWED_SIGNERS_FILE"] = str(DEFAULT_ALLOWED_SIGNERS_FILE)
    verify_cmd = [str(ROOT / "scripts" / "verify-release-signatures"), tag_ref]
    try:
        verified = subprocess.run(verify_cmd, cwd=ROOT, env=env).returncode == 0
    except KeyboardInterrupt:
        sys.exit(f"Interrupted. Verify and push: scripts/verify-release-signatures {tag_ref} && "
                 f"git push origin {tag_ref}\nOr abandon: git tag -d {tag}")
    if not verified:
        git("tag", "-d", tag)
        sys.exit(f"Signature verification failed, deleted local tag {tag}")

    try:
        git("push", "origin", tag_ref)
    except (subprocess.CalledProcessError, KeyboardInterrupt) as exc:
        sys.exit(f"{describe_failure(exc)}\nRetry: git push origin {tag_ref}\nOr abandon: git tag -d {tag}")
    print(f"Pushed {tag}. The release workflow (.github/workflows/release.yml) is now running.")


def main() -> None:
    parser = argparse.ArgumentParser(description="Release cli-tools")
    phase = parser.add_mutually_exclusive_group(required=True)
    phase.add_argument("--bump", choices=["major", "minor", "patch"],
                       help="Prepare a release PR (changelog entry on stdin)")
    phase.add_argument("--tag", action="store_true", help="Sign, verify and push the tag for the merged release")
    parser.add_argument("--dry-run", action="store_true", help="Show what --bump would do without making changes")
    args = parser.parse_args()
    sys.stdout.reconfigure(line_buffering=True)

    if args.tag:
        if args.dry_run:
            parser.error("--dry-run only applies to --bump")
        tag_release()
        return

    entry = sys.stdin.read().strip()
    if not entry:
        sys.exit("No changelog entry provided on stdin")

    if not args.dry_run:
        prepare(args.bump, entry)
        return

    old = current_version()
    new = bump_version(old, args.bump)
    print(f"Version: {old} -> {new}")
    print(f"Changelog:\n{entry}\n")
    print("(dry run uses the local VERSION, the real run uses origin/main)")
    print("(dry run, no changes made)")


if __name__ == "__main__":
    main()
