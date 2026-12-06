# Release cli-tools

You are performing a release of cli-tools. Arguments: $ARGUMENTS

## Step 1: Determine bump level

The release is cut from `origin/main`, not the local checkout. Run `git fetch origin --tags` first and read every file below with `git show refs/remotes/origin/main:<file>`.

Parse `$ARGUMENTS` for `--bump {major,minor,patch}`. If no `--bump` argument is provided, determine the bump level automatically:

1. Find the latest version tag: `git describe --tags --abbrev=0 --match 'v[0-9]*' refs/remotes/origin/main` (none means first release, compare against the root commit).
2. Get the commits since that tag: `git log refs/tags/<tag>..refs/remotes/origin/main --oneline`
3. Classify:
   - **minor**: any new tool, new command, or new option
   - **patch**: only fixes, docs, refactoring, tests, CI
   - **NEVER bump major** unless the user explicitly passed `--bump major`

State the bump level and why.

## Step 2: Ensure documentation is up to date

Review the commits since the last tag and check that README.md and CLAUDE.md on `origin/main` reflect them (new tools, changed usage, layout or workflow changes). If anything is stale, fix it through its own PR and wait until it is merged before preparing the release, or flag it to the user. If everything is current, say so and move on.

## Step 3: Generate changelog entry

If CHANGELOG.md on `origin/main` has entries under `## [Unreleased]`, start from those and supplement with commits they don't cover. Otherwise write the entry from the commits.

One line per change, prefixed with the category:

- `- Added:` new tools or features
- `- Changed:` changes in existing functionality
- `- Improved:` material performance improvement
- `- Fixed:` bug fixes
- `- Removed:` removed tools or features

Name the tool each line is about. Keep lines user-focused: CI, agent instructions and other housekeeping don't belong. Do NOT include the version header line, the release script adds it and clears `[Unreleased]`.

## Step 4: Confirm with user

Show the current version (`git show refs/remotes/origin/main:VERSION`) → new version, the bump level and reasoning, and the changelog entry. Ask for confirmation before proceeding and revise if asked.

## Step 5: Prepare the release PR

```bash
scripts/release.py --bump <level> <<'CHANGELOG'
<changelog entry>
CHANGELOG
```

This branches `release/v<new>` from `origin/main`, commits the VERSION and CHANGELOG.md bump, pushes the branch and opens a PR. The working tree must be clean.

## Step 6: Merge, then tag

Show the PR URL and tell the user to merge it with a merge commit (not squash). Once the user confirms it is merged, run:

```bash
scripts/release.py --tag
```

This SSH-signs tag `v<version>` on the merge commit of the release PR, checks it with `scripts/verify-release-signatures` and pushes it only if verification passes. The tag push runs `.github/workflows/release.yml`, which builds bottles, creates the GitHub release and updates `Formula/cli-tools.rb` in sunstoneinstitute/homebrew-tap.
