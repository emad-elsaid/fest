# Changelog

Notable changes per release, newest first.

## Unreleased

### Changed
- Manager interface split into a small `Manager` plus optional capability interfaces; custom managers can be plugged in with `fest.Register`
- `apply`, `save` and `update` exit 1 when any manager fails; `diff` exits 1 when the system differs from the declared state
- `samber/lo` replaced with stdlib `slices`; `Wanted()` and list caches return copies

### Added
- `-yes`/`-y` non-interactive flag, honored before or after the command
- `fest.Sysctl` kernel parameter manager, persisted in `/etc/sysctl.d/99-fest.conf`
- `fest.Hostname` persistent hostname manager
- `fest.IgnorePackage` version pinning via a consolidated IgnorePkg line in `/etc/pacman.conf`
- `save` now captures system config (timezone, NTP, locale, keyboard) and the hostname
- `version` command and `fest.Version()`
- Generated API reference page on the website (`docs/api.html` via
  `cmd/gendocs`, kept in sync by a CI check)
- CI: gofmt check, golangci-lint, race detector, coverage

## v0.11.0
- pacman data consolidated in a pure Go `alpm` package

## v0.10.0
- Resource managers and stow hardened; diff time cut across the hot paths

## v0.9.0
- Diff and apply startup work reduced

## v0.8.0
- `expac`, `fd` and `diff` replaced with pure Go subpackages; pacman database
  hardening and Include resolution fixes

## v0.7.0
- `go-alpm`/libalpm replaced with a pure Go pacman DB reader; no cgo or
  libalpm headers required to build

## v0.6.0
- GNU stow replaced with a pure Go implementation, verified by parity tests
  against the real binary

## v0.5.0
- Performance improvements across diff/apply; save state hardening

## v0.4.0
- `save` writes files with a `save_` prefix; VM end-to-end test suite

## v0.3.2
- `update` also upgrades AUR packages; 22 latent bugs fixed from a systematic
  audit; orphaned system files reported correctly after package reinstalls

## v0.3.1
- Orphaned system files recorded in state are reported as installed

## v0.3.0
- `update` command: upgrade packages, skipping version-locked ones
- Diff speedup: cached installed lists, no sudo for the symlink scan

## v0.2.0
- Socket-activated services treated as implicitly present

## v0.1.1
- Embedded yay for AUR support; license switched to GPL v3; concurrency fix
  while saving

## v0.1.0
- Initial release: pacman, flatpak, npm, Go packages, Ruby gems, systemd
  units, user groups, system files and dotfiles via stow; apply/save/diff
  commands
