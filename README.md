# Fest

[![Go Reference](https://pkg.go.dev/badge/github.com/emad-elsaid/fest.svg)](https://pkg.go.dev/github.com/emad-elsaid/fest)
[![Go Report Card](https://goreportcard.com/badge/github.com/emad-elsaid/fest)](https://goreportcard.com/report/github.com/emad-elsaid/fest)
[![License](https://img.shields.io/github/license/emad-elsaid/fest)](https://github.com/emad-elsaid/fest/blob/master/LICENSE)

A declarative system configuration management framework for Arch Linux written in Go.

> **Note**: This is a complete rewrite from the original Ruby implementation. The Go version provides
> better performance, type safety, and easier distribution as a single binary.

## Overview

`fest` allows you to declare your entire system state (packages, services, files, configurations) as Go code, and synchronizes your Arch Linux system to match that declared state. Think of it as a type-safe, compiled alternative to configuration management tools like Ansible or NixOS, specifically tailored for Arch Linux.

The full API reference is [generated from the source](https://fest.emadelsaid.com/api.html).

## Features

- **Declarative Configuration**: Define what you want, not how to get it
- **Package Management**: Manages pacman packages (including AUR via embedded yay)
- **Version Pinning**: Keep packages at their current version via pacman's IgnorePkg
- **Multiple Package Managers**: Support for Flatpak, npm, Go packages, Ruby gems
- **System Configuration**: Timezone, locale, keyboard settings, hostname
- **Kernel Parameters**: Sysctl declarations persisted in /etc/sysctl.d/99-fest.conf
- **Systemd Services**: Enable/disable system and user services, timers, and sockets
- **User Groups**: Manage user group memberships
- **System Files**: Deploy and track system configuration files
- **Dotfile Management**: Built-in GNU Stow-compatible symlink farm for user dotfiles
- **Broken Symlink Cleanup**: Automatically detect and remove broken symlinks
- **Two-Phase Execution**: Preview changes before applying (diff mode)
- **Updates**: Upgrade installed packages while respecting version pins
- **State Tracking**: Knows what it installed and can clean up unwanted resources
- **Dependency Awareness**: Won't remove packages that other wanted packages depend on

## Installation

### Prerequisites

Before using this framework, ensure you have:

1. Arch Linux system
2. Go 1.26+ installed

fest is pure Go: no C toolchain, libalpm headers, or `CGO_ENABLED=1` are required.

**Note**: This project includes an embedded copy of [yay](https://github.com/Jguer/yay) for AUR package management and a pure Go reimplementation of [GNU Stow](https://www.gnu.org/software/stow/) for dotfiles. yay's package database reads are also pure Go, so no separate yay, stow, or libalpm development files are required. The `expac`, `pacman-conf`, `fd`, and `diff` functionality fest needs is likewise implemented in-process, so none of those binaries are required.

### Quick Start

1. Create a new Go module for your system configuration:

```bash
mkdir -p ~/mysystem
cd ~/mysystem
go mod init mysystem
go get github.com/emad-elsaid/fest
```

2. Create your configuration file (e.g., `main.go`):

```go
package main

import "github.com/emad-elsaid/fest"

func init() {
    // Declare packages
    fest.Package(
        "vim",
        "git",
        "docker",
        "firefox",
    )

    // Enable services
    fest.SystemService("docker")

    // Configure system
    fest.Timedate("America/New_York", true)
    fest.Locale("en_US.UTF-8 UTF-8")
}

func main() {
    fest.Main()
}
```

3. Run commands:

```bash
# Preview what would change
go run . diff

# Apply configuration
go run . apply

# Update installed packages (skipping version-pinned ones)
go run . update

# Save current system state back to Go files
go run . save
```

## Usage

### Commands

- **`apply`**: Synchronize your system to match the declared configuration
  - Installs missing packages
  - Enables/disables services
  - Deploys system files
  - Removes unwanted resources (with confirmation, or immediately with `-y`)

- **`diff`**: Show what would change without making any modifications
  - Useful for previewing changes before applying
  - Safe to run anytime
  - Exits 1 when the system differs from the declared state, so it can gate CI

- **`save`**: Capture current system state as Go code
  - Generates `.go` files with function calls that match your system
  - Captures timezone, locale, keyboard and hostname alongside packages
  - Useful after manual installations to capture them declaratively

- **`update`**: Upgrade installed packages to newer versions
  - Updates each package manager's declared packages
  - Skips packages locked to a specific version (e.g. `eslint@8.50.0`)
  - Enforces declared `fest.IgnorePackage` entries before the pacman upgrade
  - Runs a full system upgrade for pacman (IgnorePkg entries are respected)

- **`version`**: Print the fest version this program was built against

`apply`, `save` and `update` exit 1 when any manager fails, so scripts and CI
can trust the exit code.

### Non-Interactive Mode

Pass `-y`/`-yes` to auto-confirm every prompt (uninstall confirmations,
overwriting externally modified files, stow conflicts):

```bash
go run . apply -y
```

With `-y`, externally modified tracked files are backed up and then overwritten,
and stow conflicts overwrite the target file (directories are kept).

### Environment

- **`FEST_DEBUG`**: Set to any non-empty value to show debug logs. Debug output
  is hidden by default.

### Package Management

#### Pacman Packages

```go
// Individual packages
fest.Package("vim", "git", "docker")

// Package groups
fest.PackageGroup("base-devel")

// Keep packages at their current version during upgrades
// (writes one consolidated IgnorePkg line to /etc/pacman.conf,
//  with a .fest.bak backup alongside)
fest.IgnorePackage("linux", "docker")
```

#### Flatpak Applications

```go
fest.Flatpak(
    "com.slack.Slack",
    "org.mozilla.firefox",
)
```

#### NPM Packages (Global)

```go
fest.NpmPackage(
    "typescript",
    "@vue/cli",
    "eslint@8.50.0",  // Version pinning
)
```

#### Go Packages

```go
fest.GoPackage(
    "github.com/golangci/golangci-lint/cmd/golangci-lint@latest",
    "golang.org/x/tools/cmd/goimports",
)
```

#### Ruby Gems

```go
fest.RubyGem(
    "bundler",
    "rails@7.0.0",  // Version pinning
)
```

### System Configuration

#### Timezone and NTP

```go
fest.Timedate("America/New_York", true)  // timezone, enable NTP
```

#### Locale

```go
fest.Locale("en_US.UTF-8 UTF-8")
```

#### Keyboard

```go
fest.Keyboard(
    "us",        // keymap
    "us",        // layout
    "pc105",     // model
    "",          // variant
    "ctrl:nocaps", // options
)
```

#### Hostname

```go
fest.Hostname("mybox")
```

#### Kernel Parameters

```go
fest.Sysctl(
    "kernel.dmesg_restrict=1",
    "fs.inotify.max_user_watches=1048576",
)
```

Declarations are persisted in `/etc/sysctl.d/99-fest.conf` (the file is
regenerated to exactly mirror them) and applied live with `sysctl -w`.
Removed declarations stop being reasserted at boot; their live value
persists until reboot.

### Systemd Services

```go
// System services
fest.SystemService("docker", "sshd")
fest.SystemTimer("fstrim")
fest.SystemSocket("docker")

// User services
fest.Service("syncthing")
fest.Timer("backup")
fest.Socket("pipewire")
```

### User Groups

```go
fest.Group("docker", "wheel", "audio", "video")
```

### System Files

Place files in a `system/` directory mirroring their target paths:

```
system/
  etc/
    hosts
    pacman.conf
  usr/
    local/
      bin/
        myscript
```

```go
// Automatically discovers and manages files in system/
fest.SystemFilesDir("system")
```

### Dotfiles with GNU Stow semantics

Place your dotfiles in `user/` directory:

```
user/
  .config/
    nvim/
      init.vim
  .bashrc
  .vimrc
```

Dotfiles are automatically managed when using `apply` or `save` commands.
The `stow` subpackage implements the GNU Stow algorithm in Go: it creates
relative symlinks in `$HOME`, folds directories into a single link when
possible, unfolds them when several packages share a path, and supports
`--adopt` semantics (used by `save`) plus `--override` matching.

GNU Stow's ignore rules apply: VCS metadata, editor backup/autosave files and
root-level `README*`/`LICENSE*`/`COPYING` are skipped. A package's
`.stow-local-ignore` (or `$HOME/.stow-global-ignore`) replaces the built-in
ignore list, using the same pattern syntax as GNU Stow.

### Lifecycle Hooks

Execute custom code before or after resource synchronization:

```go
// Run after docker is installed
fest.After(fest.ResourcePackages, func() {
    // Custom setup logic
})

// Run before applying configuration
fest.OnCommand(fest.PhaseBeforeApply, func() {
    // Pre-apply checks
})
```

## Architecture

### Two-Phase Execution

1. **Configuration Phase**: Builds lists of desired state by executing your Go code
2. **Synchronization Phase**: Compares current state with desired state and applies changes

### Manager Interface

All resource types implement the same small interface, with optional
capabilities as separate interfaces:

```go
type Manager interface {
    ResourceName() ResourceName
    Wanted() []string
    Match(want, have string) bool
    ListInstalled() ([]string, error)
    Install(pkgs []string) error
    Uninstall(pkgs []string) error
}

// Optional capabilities: ExplicitLister, ExplicitMarker, DependencyTracker,
// Updater, GoSaver, ImplicitWanter, UninstallPreviewer
```

### State Tracking

- Pacman packages: Uses pacman's built-in explicit/dependency tracking
- System files: Maintains state in `~/.local/share/dotfiles/system-files-state.json`
- Kernel parameters: The declaration itself is the state, in `/etc/sysctl.d/99-fest.conf`
- pacman.conf: A `.fest.bak` copy is written next to it before fest rewrites IgnorePkg
- Dotfiles: managed by the built-in `stow` package (GNU Stow-compatible symlinks)
- Services: Tracked via systemd's enabled/disabled state

## Advanced Topics

### Modular Configuration

Organize your configuration into multiple files:

```
mysystem/
  main.go           # Entry point
  packages.go       # Package declarations
  services.go       # Service declarations
  system.go         # System configuration
```

Each file can have `init()` functions that declare resources:

```go
// packages.go
package main

import "github.com/emad-elsaid/fest"

func init() {
    fest.Package("vim", "git")
}
```

### Machine-Specific Configuration

Use build tags or environment variables for machine-specific config:

```go
// +build workstation

package main

import "github.com/emad-elsaid/fest"

func init() {
    fest.Package("docker", "kubectl")
}
```

### Custom Dependencies

Add custom dependency checks:

```go
fest.OnCommand(fest.PhaseBeforeApply, func() {
    // Custom validation logic
})
```

## Troubleshooting

### Dependency Errors

If you see dependency errors, ensure all required tools are installed:

```bash
go run . apply     # Checks dependencies and attempts to install missing ones
go run . diff      # Checks dependencies without installing anything
```

### Permission Issues

Some operations require sudo. The tool will prompt for sudo password when needed.

### State Conflicts

If the state file becomes corrupted:

```bash
rm ~/.local/share/dotfiles/system-files-state.json
go run . apply  # Rebuilds state
```

## Comparison to Other Tools

| Feature             | fest      | Ansible | NixOS |
|---------------------|-----------|---------|-------|
| Language            | Go        | YAML    | Nix   |
| Type Safety         | ✓         | ✗       | ✓     |
| Compilation         | ✓         | ✗       | ✓     |
| Arch-Specific       | ✓         | ✗       | ✗     |
| Requires New Distro | ✗         | ✗       | ✓     |
| Learning Curve      | Low       | Medium  | High  |

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for the dev
setup, test/lint commands and how to add a resource manager, and
[CHANGELOG.md](CHANGELOG.md) for the release history.

To add a new resource manager:

1. Implement the `Manager` interface (plus optional capabilities as needed)
2. Add it to `allManagers()` in `main.go`, or register it from your own config
   with `fest.Register(myManager{})`
3. Create public functions for users to declare resources

```go
// Custom managers run after the built-ins during apply/diff/save/update.
type myManager struct{}

func (m myManager) ResourceName() fest.ResourceName { return "My resource" }
// ... implement Wanted, Match, ListInstalled, Install, Uninstall

func init() {
    fest.Register(myManager{})
}
```

## Migration from Ruby Version

If you're migrating from the original Ruby implementation:

1. The API is very similar but uses Go syntax instead of Ruby
2. Replace `require` statements with `import`
3. Replace `do` blocks with `func init()` functions
4. The command structure is the same (`apply`, `save`, `diff`, `update`)

## License

This project is licensed under the GNU General Public License v3.0 - see the [LICENSE](LICENSE) file for details.

This project incorporates code from [yay](https://github.com/Jguer/yay) which is also licensed under GPL v3.

