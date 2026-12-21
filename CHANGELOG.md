# Changelog

This project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

- Added: sunstone-release-tag signs and pushes a release tag after checking the branch, the version file and the release key against the org signer list.

## [0.3.1] - 2026-12-07

- Fixed: cli-tools 0.3.0 bottles failed to build, 0.3.1 ships them.

## [0.3.0] - 2026-12-07

- Changed: cli-tools bottles are built for macOS Tahoe and Golden Gate; macOS Sequoia builds from source.
- Added: opkssh-login runs `opkssh login` and opens the sign-in in oidc-browser, so the window closes when login completes.
- Added: oidc-browser `--callback-path` makes only that callback path count as login completion, for clients whose entry page shares the callback port (opkssh).

## [0.2.0] - 2026-12-03

- Added: oidc-browser posts the distributed notification `ai.sunstoneinstitute.oidc-browser.login-opened` with the requesting PID and the browser window frame, so a listening app (such as op-who) can show which command started the login.
- Improved: oidc-browser opens the login window behind the current app and raises it only if login still needs input after `--raise-after` seconds (default 3). Focus returns as soon as the login reaches the callback.
- Changed: macOS binaries in the Homebrew bottles are notarized.
- Fixed: oidc-browser rejects browser bundle IDs outside `[a-z0-9.-]`, which could otherwise inject AppleScript.
- Fixed: oidc-browser still opens the login URL when it can't script the browser, for example when Automation permission is denied. The window then stays open after login.

## [0.1.1] - 2026-11-23

- Changed: macOS binaries in the Homebrew bottles are signed with Developer ID and hardened runtime.

## [0.1.0] - 2026-11-23

- Added: `oidc-browser` opens an OIDC login URL in a new browser window and closes it when kubelogin's callback listener exits.
- Added: install all tools with `brew install sunstoneinstitute/tap/cli-tools`.
