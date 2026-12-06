# Agent Guide: fest

A declarative system configuration management framework for Arch Linux written in Go.
Users declare their desired system state (packages, services, files, configs) as Go code,
and `fest` syncs the actual system to match. It is imported as a library by the user's
program, with `fest.Main()` as the entry point.

## Build & Run Commands

### Standard Operations
```bash
# Run the CLI (primary usage pattern)
go run . diff        # Preview changes without applying
go run . apply       # Synchronize system to match declared configuration
go run . update      # Upgrade installed packages, skipping version-locked ones
go run . save        # Save current system state as Go code

# Build binary
go build             # Outputs ./fest
go build -o mysystem # Custom binary name

# Dependency management
go mod tidy          # Clean and update dependencies
go mod download      # Download dependencies without installing
go get -u ./...      # Update all dependencies
```

### Testing
Tests live alongside their sources (`*_test.go`). They use
`testify/require` (direct dependency); `gock` (HTTP mocking) and `cupaloy`
(snapshot testing) appear in some tests. Follow Go table-driven conventions:
```bash
go test ./...                    # Run all tests
go test -v ./...                 # Verbose output
go test -run TestFuncName        # Run single test function
go test -run TestFuncName/SubTest # Run specific subtest
go test ./yay/...                # Run vendored yay tests
go test -race ./...              # Run with race detector
go test -cover ./...             # Show coverage
```

### Code Quality
```bash
gofmt -w .           # Format all Go files
go vet ./...         # Run Go's built-in linter
go mod verify        # Verify dependencies
```

## Project Structure

```
/home/emad/code/fest/
├── main.go               # Entry point: Fest.Main(), CLI flags, commands (apply/save/diff/update/version)
├── interface.go          # Manager interface + optional capabilities, Before/After/OnCommand, Register
├── resources.go          # All ResourceName constants
├── common.go             # Shared utilities (addUnique, askYesNo, subtract, intersect)
├── dependencies.go       # Dependency (tool) checking and installation
├── logger.go             # Custom slog pretty handler + log helpers
├── pacman.go             # pacman package manager (incl. AUR via embedded yay)
├── flatpak.go            # Flatpak application manager
├── go_packages.go        # Go package manager (go install)
├── npm_packages.go       # npm global package manager
├── ruby_gems.go          # Ruby gem manager
├── systemd.go            # Systemd service/timer/socket manager
├── hostname.go           # Persistent hostname manager
├── sysctl.go             # Kernel parameter manager (sysctl.d)
├── pacman_ignore.go      # pacman.conf IgnorePkg manager (version pinning)
├── version.go            # Version reported from build info
├── system_config.go      # System configuration (timezone, locale, keyboard)
├── system_files.go       # Deploy and track system configuration files
├── system_files_state.go # State tracking for system files
├── user_groups.go        # User group membership management
├── user_stow.go          # Dotfile manager using the stow subpackage
├── user_symlinks.go      # Broken symlink cleanup
├── stow/                 # Pure Go GNU Stow-compatible symlink farm engine
├── alpm/                 # Pure Go pacman data: DBs, pacman.conf, deps, vercmp
├── fd/                   # Pure Go symlink walker (replaces fd)
├── diffutils/            # Pure Go unified diff writer (replaces diff)
├── cmd/gendocs/          # Generates docs/api.html from the exported API
├── yay/                  # Vendored copy of yay (AUR helper), GPL v3
│   └── pkg/              # yay internal subpackages (db, dep, settings, sync, ...)
│       └── db/ialpm/     # yay's db.Executor adapter over the alpm package
├── docs/                 # GitHub Pages site (index.html, generated api.html, CNAME)
├── example/              # Example user configuration (uses a replace directive)
├── go.mod                # Module definition (go 1.26) - github.com/emad-elsaid/fest
└── *_test.go             # Table-driven tests alongside source files
```

## Code Style Guidelines

### Package & Imports
- Package: `package fest`
- Group imports: stdlib, external, then local (with blank lines between groups)
- Use `github.com/emad-elsaid/types` for command execution (`types.Cmd()`)
- Use stdlib `slices`/`maps` for functional utilities; `samber/lo` is not a dependency

### Naming Conventions
- **Types**: Descriptive types with clear purpose (e.g., `Manager`, `ResourceName`, `CommandPhase`, `Callback`, `dependency`)
- **Constants**: PascalCase with prefix (e.g., `ResourcePackages`, `PhaseBeforeApply`)
- **Public API**: PascalCase exported functions (e.g., `Main()`, `Package()`, `Service()`)
- **Internal**: Short, descriptive lowercase names (e.g., `pm`, `mgr`, `rn`, `wg`, `wantedX`)

### Code Organization
- **Keep functions short**: Break complex logic into smaller functions
- **Interface-driven design**: All resource managers implement the `Manager` interface; optional capabilities (`ExplicitLister`, `ExplicitMarker`, `DependencyTracker`, `Updater`, `GoSaver`, `ImplicitWanter`, `UninstallPreviewer`) are separate interfaces
- **Callback system**: Use `Before()`, `After()`, `OnCommand()` for hooks
- **Two-phase execution**: Separate diff (preview) from apply (sync)

### Error Handling
- Return errors from cmd functions; `Main()` logs and exits non-zero
- `checkFatal(err, msg)` only at the CLI boundary (`Main` itself); never mid-library
- `checkWarn(err, msg)` for non-critical errors that shouldn't stop execution
- `infoIf(cond, msg, ...)` / `logIf(cond, level, msg, ...)` for conditional logging
- Log errors with structured logging: `slog.Error()`, `slog.Warn()`
- Exit codes: 0 success (and diff with no changes), 1 on any manager failure or pending diff changes

### Logging
- Use structured logging with `log/slog`
- Custom pretty handler (`newPrettyHandler`) for user-facing output
- Custom success level: `levelSuccess = slog.Level(2)`, via `logSuccess(msg, ...)`
- Log levels: `slog.Debug()`, `slog.Info()`, `slog.Warn()`, `slog.Error()`
- Include context: `slog.Info("msg", "key", value, "count", len(items))`

### Comments & Documentation
- Every exported function/type must have a godoc comment
- Comments start with the name of the thing being documented
- Inline comments for complex logic, not obvious statements

### Types
- Use `any` instead of `interface{}`
- Define type aliases for clarity (e.g., `type ResourceName string`)
- Prefer explicit types over generic interfaces

### Concurrency
- Use `sync.WaitGroup` for parallel operations
- Prefer `wg.Go()` over `wg.Add(1)` + `go func()`
- Run independent package managers in parallel during diff/save
- Run package managers sequentially during apply (for Before/After callbacks)
- `Wanted()` returns a copy (`slices.Clone`); never return live backing slices
- Declaration functions (`Package`, `Service`, ...) mutate globals unsynchronized: call them from `init()` only, never from goroutines or callbacks

### Testing
- Use table-driven tests with `t.Run(name, ...)` for multi-case tests
- Use `testify/require` for assertions
- Test files: `*_test.go` alongside source files
- Test function naming: `func TestFunctionName(t *testing.T)`

### Dependencies
- Minimize external dependencies
- Prefer stdlib when possible
- Direct deps include: types, color, promptui, go-version, alone,
  aur, votar, go-pacmanconf, go-srcinfo, gotext (yay), klauspost/compress,
  ulikunitz/xz, testify, gock, cupaloy (testing)

## Architecture Patterns

### Manager Interface
All resource managers implement the core interface:
- `ResourceName()` - Human-readable identifier
- `Wanted()` - User-declared resources (returns a copy)
- `Match(want, have)` - Fuzzy matching for version flexibility
- `ListInstalled()` - Currently installed resources
- `Install()`, `Uninstall()` - State mutations

Optional capabilities are separate interfaces, type-asserted where relevant:
- `ExplicitLister` - distinguishes explicit from dependency resources
- `ExplicitMarker` - marks resources as explicit
- `DependencyTracker` - dependency graph
- `Updater` - upgrade unlocked resources
- `GoSaver` - generate declarative Go code for save
- `ImplicitWanter` - resources implicitly triggered by other declarations
- `UninstallPreviewer` - per-resource uninstall actions for diff output

Users can plug in their own manager with `Register(Manager)`; registered
managers run after the built-ins.

### Callback System
- `Before(ResourceName, Callback)` - Execute before resource sync
- `After(ResourceName, Callback)` - Execute after resource sync
- `OnCommand(CommandPhase, Callback)` - Execute at command lifecycle phases
- `PhaseBeforeDiff`, `PhaseAfterDiff`, `PhaseBeforeSave`, `PhaseAfterSave`,
  `PhaseBeforeApply`, `PhaseAfterApply`, `PhaseBeforeUpdate`, `PhaseAfterUpdate`

### Commands Flow
**diff**: `PhaseBeforeDiff` → parallel `diffMgr` all managers → `PhaseAfterDiff` (exits 1 when anything differs)
**save**: `PhaseBeforeSave` → parallel `saveMgr` (GoSaver managers) → `PhaseAfterSave` (exits 1 on failures)
**apply**: `PhaseBeforeApply` → sequential sync (with Before/After per manager) → `PhaseAfterApply` (exits 1 on failures)
**update**: `PhaseBeforeUpdate` → sequential `Update` (Updater managers only, skip version-locked) → `PhaseAfterUpdate` (exits 1 on failures)

### Manager Processing Order (allManagers)
`systemConfigManager` → `hostnameManager` → `sysctlManager` → `pacmanIgnore` →
`pacman` → `flatpak` → `npmPackages` → `goPackages` → `rubyGems` →
`userGroups` → `symlinks` → `systemFiles` → systemd units
(user services/timers/sockets, then system services/timers/sockets).
`pacmanIgnore` precedes `pacman` so declared IgnorePkg entries are enforced
before pacman reads the config for installs and upgrades.

## Common Operations

### Adding New Resource Type
1. Define a `ResourceName` constant in `resources.go` (e.g., `ResourceFoo`)
2. Define a global slice for wanted items (e.g., `var wantedFoo []string`)
3. Create exported function to add items (e.g., `func Foo(items ...string) { addUnique(&wantedFoo, items...) }`)
4. Implement the `Manager` interface, plus optional capabilities as needed
5. Add to `allManagers()` in main.go (or call `Register()` from user code)

### Command Execution
Use `github.com/emad-elsaid/types`:
```go
stdout, err := types.Cmd("command", "arg1", "arg2").StdoutErr()
```

### Version Handling
For versioned resources (npm, go packages, ruby gems):
- Use `splitVer()` or `splitNpmVer()` to parse package@version
- Use `matchVersion()` for flexible matching

## Notes for Agents
- This is a library + CLI tool meant to be imported by the user's Go program
- Users declare configuration in `init()` functions, then call `fest.Main()`
- The framework operates in phases: diff (preview) → apply (sync)
- State is tracked to enable cleanup of unwanted resources (e.g., system-files state)
- Dependencies are respected - won't remove packages that others depend on
- `yay/` is a vendored GPL v3 dependency (AUR) - keep it in sync with upstream yay
- The `docs/` directory holds a GitHub Pages site; `example/` is a sample config
  that imports `fest` via a local `replace` directive
- **Keep docs in sync with code**: after any user-visible change (new resource
  type, flag, command, exit codes, behavior), update `README.md` and, when it
  is user-facing, `docs/index.html` in the same commit. Also update
  `CHANGELOG.md` under Unreleased. Never let the docs drift from the code.
- `docs/api.html` is generated: run `go run ./cmd/gendocs` (or `go generate ./...`)
  after any change to the exported API. CI fails if it is stale. New exported
  functions must be added to the group table in `cmd/gendocs/main.go`.
