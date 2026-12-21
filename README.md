# cli-tools

Sunstone CLI tools. Go tools build on macOS and Linux. Swift tools are macOS only.

## Installation

    brew install sunstoneinstitute/tap/cli-tools

macOS on Apple Silicon gets prebuilt bottles. Elsewhere brew builds from source.

## Development setup

    brew bundle                 # Go. Swift comes from Xcode or `xcode-select --install`.

## Tools

- `opkssh-login` runs `opkssh login` and opens the sign-in in `oidc-browser`, which closes the window when login completes. Example: `opkssh-login --auto-refresh --ssh-agent`.
- `sunstone-release-tag vX.Y.Z` signs and pushes a release tag for the repo you are in. It checks that you are on the up-to-date default branch with a clean tree, that the version file (`VERSION`, `Cargo.toml` or `pyproject.toml` in the repo root, or `--version-file PATH`, or `--version-file none` when the tag is the version) matches the tag, and that your release key (`git config --global sunstone.releaseSigningKey ~/.ssh/<key>.pub`) is in the org variable `SUNSTONE_ALLOWED_TAG_SIGNERS`. Run it in a terminal: the key asks for a PIN and a touch.

## Layout

| Path | Contents |
|---|---|
| `go/cmd/<tool>/` | One Go tool per directory. Single module `github.com/sunstoneinstitute/cli-tools/go`. |
| `swift/Sources/<tool>/` | One Swift executable per directory, using swift-argument-parser. Auto-discovered by `Package.swift`. |
| `swift/Tests/<tool>Tests/` | Tests for a Swift tool (`@testable import <tool>`, hyphens become underscores). |
| `bin/` | Build output (git-ignored). |

Tool names must be unique across Go and Swift.

## Usage

    scripts/new-tool go <name>      # or: scripts/new-tool swift <name>
    make                            # build all tools into bin/ (Swift skipped on Linux)
    make test                       # go vet + go test, swift test
    make sign                       # build, then Developer ID sign bin/* (macOS)
    make clean

## Releasing

Add user-facing changes to `## [Unreleased]` in CHANGELOG.md as you go. A release has two phases:

1. Run `/release` in Claude Code (or `scripts/release.py --bump <level>` with the changelog entry on stdin).
   It branches `release/v<new>` from `origin/main`, commits the VERSION and CHANGELOG.md bump, pushes the
   branch and opens a PR. Merge that PR with a merge commit, not squash.
2. Run `scripts/release.py --tag`. It SSH-signs tag `v<version>` on the merge commit of the release PR, checks it with
   `scripts/verify-release-signatures` and pushes the tag only if verification passes.

Allowed signing keys are in `.github/allowed_signers`. The verifier reads that file as of the previous
release tag, so a key added in a release PR counts only from the next release. The first release after
the file was added runs with `ALLOWED_SIGNERS_FILE=.github/allowed_signers` locally and the `ALLOWED_SIGNERS`
environment variable set in CI; remove the variable afterwards.

The required `Signatures` PR check runs the same commit check against `.github/allowed_signers` on `main`,
so a commit the release would reject cannot be merged.

GitHub signs Dependabot's commits with its own key, which is not an allowed signer. Re-sign them before
merging, or the `Signatures` check fails:

```bash
gh pr checkout <n> && git commit --amend --no-edit -S && git push --force-with-lease
```

For a PR with several Dependabot commits, use `git rebase --force-rebase -S origin/main` instead of the amend.

The tag runs `.github/workflows/release.yml`: it builds macOS bottles, creates the GitHub release, and
updates `Formula/cli-tools.rb` in [sunstoneinstitute/homebrew-tap](https://github.com/sunstoneinstitute/homebrew-tap).
Release bottles are signed with Developer ID and hardened runtime by `scripts/macos-codesign`, then notarized by `scripts/macos-notarize`.
The `release-signed` GitHub environment holds the Apple and tap secrets plus the variable `APPLE_TEAM_ID`.
Per-tool entitlements go in `macos/entitlements/<tool>.plist`. The formula template is `.github/homebrew/cli-tools.rb.template`.
