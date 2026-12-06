package fest

import (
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

// Main is the entry point for the archlinux configuration management system.
// It handles command-line argument parsing and dispatches to the appropriate command handler.
//
// Available commands:
//   - apply: Synchronize system state with declared configuration
//   - save: Save current system state as declarative Go code
//   - diff: Show what would change without making actual changes
//   - update: Upgrade installed packages, skipping version-locked ones
//
// This function should be called from your main package after declaring your desired configuration.
func Main() {
	slog.SetDefault(slog.New(newPrettyHandler(os.Stdout)))

	// Handle help before flag parsing: flag.Parse would otherwise consume
	// --help/-h and print the flag package's stub banner instead of our usage.
	for _, arg := range os.Args[1:] {
		if arg == "help" || arg == "--help" || arg == "-h" || arg == "-help" {
			usage()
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

	switch command {
	case commandApply:
		cmdApply(dotfilesStowDir())
	case commandSave:
		cmdSave(dotfilesStowDir())
	case commandDiff:
		cmdDiff()
	case commandUpdate:
		cmdUpdate()
	default:
		slog.Error("Unknown command", "command", command)
		fmt.Println()
		usage()
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`Usage: <program> [COMMAND]

A declarative system configuration management tool for Arch Linux.

Commands:
    apply       Synchronize system state with declared configuration
                (installs packages, enables services, copies files, etc.)

    save        Save current system state as declarative Go code
                (useful for capturing manual changes)

    diff        Dry-run simulation showing what would change
                without making any actual changes

    update      Upgrade installed packages, skipping packages that
                are locked to a specific version

    help        Show this help message

Examples:
    go run . diff     # See what would change
    go run . apply    # Apply configuration
    go run . save     # Save current state to Go files

Configuration:
    Define your system configuration by calling functions like:
        fest.Package("vim", "git")
        fest.Service("docker")
        fest.Timedate("America/New_York", true)

Environment:
    FEST_DEBUG  Show debug logs (hidden by default)
`)
}

// dotfilesStowDir returns the stow directory inside the current working dir.
func dotfilesStowDir() string {
	dotfilesDir, err := workingDir()
	checkFatal(err, "Failed to get current working dir")
	return filepath.Join(dotfilesDir, "user")
}

// allManagers returns all package managers in the order they should be processed.
func allManagers() []packageManager {
	userServices := &systemdManager{
		resource:     ResourceUserServices,
		unitType:     "service",
		user:         true,
		wanted:       &services,
		funcName:     "Service",
		filename:     "services.go",
		socketWanted: &sockets,
	}
	userSockets := &systemdManager{
		resource: ResourceUserSockets,
		unitType: "socket",
		user:     true,
		wanted:   &sockets,
		funcName: "Socket",
		filename: "sockets.go",
	}
	sysServices := &systemdManager{
		resource:     ResourceSystemServices,
		unitType:     "service",
		user:         false,
		wanted:       &systemServices,
		funcName:     "SystemService",
		filename:     "system_services.go",
		socketWanted: &systemSockets,
	}

	return []packageManager{
		systemConfigManager{},
		&pacman{},
		flatpak{},
		npmPackages{},
		goPackages{},
		rubyGems{},
		userGroups{},
		symlinks{},
		systemFiles{},
		userServices,
		&systemdManager{
			resource: ResourceUserTimers,
			unitType: "timer",
			user:     true,
			wanted:   &timers,
			funcName: "Timer",
			filename: "timers.go",
		},
		userSockets,
		sysServices,
		&systemdManager{
			resource: ResourceSystemTimers,
			unitType: "timer",
			user:     false,
			wanted:   &systemTimers,
			funcName: "SystemTimer",
			filename: "system_timers.go",
		},
		&systemdManager{
			resource: ResourceSystemSockets,
			unitType: "socket",
			user:     false,
			wanted:   &systemSockets,
			funcName: "SystemSocket",
			filename: "system_sockets.go",
		},
	}
}

// cmdDiff shows what would change without making actual changes.
func cmdDiff() {
	runPhase(PhaseBeforeDiff)

	stow := newUserStow()
	checkWarn(stow.Diff(), "Failed to diff stow")

	var wg sync.WaitGroup
	for _, mgr := range allManagers() {
		wg.Go(func() {
			checkWarn(diffMgr(mgr, mgr.Wanted()), "Failed to diff "+string(mgr.ResourceName()))
		})
	}
	wg.Wait()

	runPhase(PhaseAfterDiff)
	logSuccess("Diff complete")
}

// cmdUpdate upgrades installed resources to newer versions, skipping any that
// are locked to a specific version.
func cmdUpdate() {
	runPhase(PhaseBeforeUpdate)

	for _, mgr := range allManagers() {
		runCallbacks(mgr.ResourceName(), callbackBefore)

		if err := mgr.Update(); err != nil {
			checkWarn(err, "Failed to update "+string(mgr.ResourceName()))
		}

		runCallbacks(mgr.ResourceName(), callbackAfter)
	}

	runPhase(PhaseAfterUpdate)
	logSuccess("Update complete")
}

// cmdSave saves the current system state as declarative Go code.
func cmdSave(stowDir string) {
	// Create stowDir if it doesn't exist
	if err := os.MkdirAll(stowDir, 0755); err != nil {
		checkFatal(err, "Failed to create stow directory")
	}

	runPhase(PhaseBeforeSave)

	stow := newUserStow()
	checkFatal(stow.Save(), "Failed to save with stow")

	var wg sync.WaitGroup
	for _, mgr := range allManagers() {
		wg.Go(func() {
			checkWarn(mgr.SaveAsGo(mgr.Wanted()), "Failed to save "+string(mgr.ResourceName()))
		})
	}
	wg.Wait()

	runPhase(PhaseAfterSave)
}

// cmdApply synchronizes the system state with the declared configuration.
func cmdApply(stowDir string) {
	requireDir(stowDir)
	runPhase(PhaseBeforeApply)

	stow := newUserStow()
	checkFatal(stow.Apply(), "Failed to apply with stow")

	for _, mgr := range allManagers() {
		runCallbacks(mgr.ResourceName(), callbackBefore)

		err := syncMgr(mgr, mgr.Wanted())
		if err != nil {
			checkWarn(err, "Failed to sync "+string(mgr.ResourceName()))
		}

		runCallbacks(mgr.ResourceName(), callbackAfter)
	}

	runPhase(PhaseAfterApply)
}
