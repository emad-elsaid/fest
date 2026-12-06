package fest

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

const (
	commandApply  = "apply"
	commandSave   = "save"
	commandDiff   = "diff"
	commandUpdate = "update"
)

// assumeYes auto-confirms every prompt so commands run non-interactively.
var assumeYes bool

// Main is the entry point: parse flags, run the requested command, exit non-zero on failure.
func Main() {
	slog.SetDefault(slog.New(newPrettyHandler(os.Stdout)))

	// flag stops at the first non-flag argument, so `apply -y` would leave -y unread; accept the flag in any position.
	os.Args = extractYesFlag(os.Args)

	// Handle help and version before flag parsing: flag.Parse would otherwise
	// consume --help/-h and print the flag package's stub banner instead of our usage.
	for _, arg := range os.Args[1:] {
		switch arg {
		case "help", "--help", "-h", "-help":
			usage()
			return
		case "version", "--version":
			fmt.Println("fest", Version())
			return
		}
	}

	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		usage()
		os.Exit(1)
	}
	command := args[0]

	// Warn about extra arguments
	if len(args) > 1 {
		slog.Warn("Extra arguments ignored", "arguments", args[1:])
	}

	// Check and install dependencies
	if command == commandDiff {
		checkWarn(checkDependencies(false), "Dependency check failed")
	} else {
		checkFatal(checkDependencies(true), "Dependency check failed")
	}

	var err error
	var changes bool
	switch command {
	case commandApply:
		err = cmdApply(stowDir())
	case commandSave:
		err = cmdSave(stowDir())
	case commandDiff:
		changes, err = cmdDiff()
	case commandUpdate:
		err = cmdUpdate()
	default:
		slog.Error("Unknown command", "command", command)
		fmt.Println()
		usage()
		os.Exit(1)
	}

	if err != nil {
		slog.Error("Command failed", "command", command, "error", err)
		os.Exit(1)
	}

	// diff exits 1 when the system differs from the declared state, like diff(1).
	if changes {
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`Usage: <program> [flags] COMMAND

A declarative system configuration management tool for Arch Linux.

Commands:
    apply       Synchronize system state with declared configuration
                (installs packages, enables services, copies files, etc.)

    save        Save current system state as declarative Go code
                (useful for capturing manual changes)

    diff        Dry-run simulation showing what would change
                without making any actual changes.
                Exits 1 when the system differs from the declared state.

    update      Upgrade installed packages, skipping packages that
                are locked to a specific version

    version     Print the fest version this program was built against

    help        Show this help message

Flags:
    -yes, -y   Auto-confirm every prompt, enabling non-interactive runs
               (CI, provisioning scripts, cron). May appear before or
               after the command: fest -y apply or fest apply -y.

Exit status:
    0  success and (for diff) no changes pending
    1  a manager failed, or diff found pending changes

Examples:
    go run . diff -y    # Preview what would change
    go run . apply      # Apply configuration
    go run . save       # Save current state to Go files
    go run . apply -y   # Apply without prompting

Configuration:
    Define your system configuration by calling functions like:
        fest.Package("vim", "git")
        fest.Service("docker")
        fest.Timedate("America/New_York", true)

Environment:
    FEST_DEBUG  Show debug logs (hidden by default)
`)
}

// extractYesFlag pulls the -y/-yes/--yes tokens out of argv and turns on assumeYes.
func extractYesFlag(argv []string) []string {
	out := make([]string, 0, len(argv))
	out = append(out, argv[0])
	for _, arg := range argv[1:] {
		if arg == "-y" || arg == "-yes" || arg == "--yes" {
			assumeYes = true
			continue
		}
		out = append(out, arg)
	}
	return out
}

// stowDir returns the user dotfiles stow dir, exiting fatally when the working dir is unavailable.
func stowDir() string {
	dotfilesDir, err := workingDir()
	checkFatal(err, "Failed to get current working dir")
	return filepath.Join(dotfilesDir, "user")
}

// systemdSpec pairs one systemd manager's fixed configuration with its declaration slice.
type systemdSpec struct {
	resource     ResourceName
	unitType     string
	user         bool
	wanted       *[]string
	funcName     string
	filename     string
	socketWanted *[]string
}

// systemdManagers builds the six user/system unit managers from one spec table.
func systemdManagers() []Manager {
	specs := []systemdSpec{
		{resource: ResourceUserServices, unitType: "service", user: true, wanted: &services, funcName: "Service", filename: "services.go", socketWanted: &sockets},
		{resource: ResourceUserTimers, unitType: "timer", user: true, wanted: &timers, funcName: "Timer", filename: "timers.go"},
		{resource: ResourceUserSockets, unitType: "socket", user: true, wanted: &sockets, funcName: "Socket", filename: "sockets.go"},
		{resource: ResourceSystemServices, unitType: "service", user: false, wanted: &systemServices, funcName: "SystemService", filename: "system_services.go", socketWanted: &systemSockets},
		{resource: ResourceSystemTimers, unitType: "timer", user: false, wanted: &systemTimers, funcName: "SystemTimer", filename: "system_timers.go"},
		{resource: ResourceSystemSockets, unitType: "socket", user: false, wanted: &systemSockets, funcName: "SystemSocket", filename: "system_sockets.go"},
	}
	managers := make([]Manager, len(specs))
	for i, spec := range specs {
		managers[i] = &systemdManager{
			resource:     spec.resource,
			unitType:     spec.unitType,
			user:         spec.user,
			wanted:       spec.wanted,
			funcName:     spec.funcName,
			filename:     spec.filename,
			socketWanted: spec.socketWanted,
		}
	}
	return managers
}

// allManagers returns every resource manager in the order they should be processed.
// pacmanIgnore precedes pacman so declared IgnorePkg entries are enforced before upgrades.
func allManagers() []Manager {
	managers := []Manager{
		systemConfigManager{},
		hostnameManager{},
		sysctlManager{},
		pacmanIgnore{},
		&pacman{},
		flatpak{},
		npmPackages{},
		goPackages{},
		rubyGems{},
		userGroups{},
		symlinks{},
		systemFiles{},
	}
	managers = append(managers, systemdManagers()...)

	registerMu.Lock()
	managers = append(managers, registeredMgrs...)
	registerMu.Unlock()

	return managers
}

// cmdDiff previews changes without applying them, reporting whether anything differs.
func cmdDiff() (bool, error) {
	runPhase(PhaseBeforeDiff)

	stow := newUserStow()
	changes, stowErr := stow.Diff()
	checkWarn(stowErr, "Failed to diff stow")

	errs := []error{stowErr}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, mgr := range allManagers() {
		wg.Go(func() {
			mgrChanged, err := diffMgr(mgr, mgr.Wanted())
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				checkWarn(err, "Failed to diff "+string(mgr.ResourceName()))
				errs = append(errs, fmt.Errorf("%s: %w", mgr.ResourceName(), err))
				return
			}
			if mgrChanged {
				changes = true
			}
		})
	}
	wg.Wait()

	runPhase(PhaseAfterDiff)
	if changes {
		slog.Info("System does not match the declared configuration")
	} else {
		logSuccess("Diff complete")
	}
	return changes, errors.Join(errs...)
}

// cmdUpdate upgrades unlocked resources, aggregating manager failures.
func cmdUpdate() error {
	runPhase(PhaseBeforeUpdate)

	var errs []error
	for _, mgr := range allManagers() {
		runCallbacks(mgr.ResourceName(), callbackBefore)

		if u, ok := mgr.(Updater); ok {
			if err := u.Update(); err != nil {
				checkWarn(err, "Failed to update "+string(mgr.ResourceName()))
				errs = append(errs, fmt.Errorf("%s: %w", mgr.ResourceName(), err))
			}
		}

		runCallbacks(mgr.ResourceName(), callbackAfter)
	}

	runPhase(PhaseAfterUpdate)
	err := errors.Join(errs...)
	if err == nil {
		logSuccess("Update complete")
	}
	return err
}

// cmdSave captures current state as Go code, aggregating manager failures.
func cmdSave(stowDir string) error {
	if err := os.MkdirAll(stowDir, 0755); err != nil {
		return fmt.Errorf("failed to create stow directory: %w", err)
	}

	runPhase(PhaseBeforeSave)

	stow := newUserStow()
	if err := stow.Save(); err != nil {
		return err
	}

	var mu sync.Mutex
	var errs []error
	var wg sync.WaitGroup
	for _, mgr := range allManagers() {
		wg.Go(func() {
			if err := saveMgr(mgr); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s: %w", mgr.ResourceName(), err))
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	runPhase(PhaseAfterSave)
	return errors.Join(errs...)
}

// saveMgr persists a manager's installed resources when it supports Go generation.
func saveMgr(mgr Manager) error {
	s, ok := mgr.(GoSaver)
	if !ok {
		return nil
	}
	err := s.SaveAsGo(mgr.Wanted())
	checkWarn(err, "Failed to save "+string(mgr.ResourceName()))
	return err
}

// cmdApply syncs the system to the declared state, aggregating manager failures.
func cmdApply(stowDir string) error {
	if err := requireDir(stowDir); err != nil {
		return err
	}
	runPhase(PhaseBeforeApply)

	stow := newUserStow()
	if err := stow.Apply(); err != nil {
		return err
	}

	var errs []error
	for _, mgr := range allManagers() {
		runCallbacks(mgr.ResourceName(), callbackBefore)

		if err := syncMgr(mgr, mgr.Wanted()); err != nil {
			checkWarn(err, "Failed to sync "+string(mgr.ResourceName()))
			errs = append(errs, fmt.Errorf("%s: %w", mgr.ResourceName(), err))
		}

		runCallbacks(mgr.ResourceName(), callbackAfter)
	}

	runPhase(PhaseAfterApply)
	return errors.Join(errs...)
}
