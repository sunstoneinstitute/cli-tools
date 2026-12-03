# cli-tools

Sunstone CLI tools. Go tools build on macOS and Linux. Swift tools are macOS only.

## Installation

    brew install sunstoneinstitute/tap/cli-tools

macOS on Apple Silicon gets prebuilt bottles. Elsewhere brew builds from source.

## Development setup

    brew bundle                 # Go. Swift comes from Xcode or `xcode-select --install`.

## Tools

- `opkssh-login` runs `opkssh login` and opens the sign-in in `oidc-browser`, which closes the window when login completes. It writes the key to `~/.ssh/id_opkssh_ecdsa` (not opkssh's default `id_ecdsa`, which is often a personal key) unless `-i` is given. Example: `opkssh-login --auto-refresh --ssh-agent`.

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

Add user-facing changes to `## [Unreleased]` in CHANGELOG.md as you go. Run `/release` in Claude Code
(or `scripts/release.py --bump <level>` with the changelog entry on stdin), then `git push && git push --tags`.
The tag runs `.github/workflows/release.yml`: it builds macOS bottles, creates the GitHub release, and
updates `Formula/cli-tools.rb` in [sunstoneinstitute/homebrew-tap](https://github.com/sunstoneinstitute/homebrew-tap).
Release bottles are signed with Developer ID and hardened runtime by `scripts/codesign`, then notarized by `scripts/notarize`.
Per-tool entitlements go in `macos/entitlements/<tool>.plist`. The formula template is `.github/homebrew/cli-tools.rb.template`.
