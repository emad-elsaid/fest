package fest

import (
	"fmt"
	"log/slog"
	"sync"

	"github.com/samber/lo"
)

// ResourceName represents a package manager resource type identifier.
type ResourceName string

// packageManager defines the interface that all resource managers must implement.
// Each manager handles a specific type of system resource (packages, services, files, etc.).
type packageManager interface {
	// ResourceName returns a human-readable identifier for this resource type.
	ResourceName() ResourceName

	// Wanted returns the list of desired resources declared by the user.
	Wanted() []string

	// Match returns true if the want and have strings represent the same resource.
	// This allows for fuzzy matching (e.g., version flexibility).
	Match(want, have string) bool

	// ListInstalled returns all currently installed resources of this type.
	ListInstalled() ([]string, error)

	// ListExplicit returns resources that were explicitly installed (vs dependencies).
	// Some managers treat all resources as explicit.
	ListExplicit() ([]string, error)

	// Install installs the given resources.
	Install(pkgs []string) error

	// Uninstall removes the given resources.
	Uninstall(pkgs []string) error

	// MarkExplicit marks resources as explicitly installed.
	MarkExplicit(pkgs []string) error

	// GetDependencies returns a map of resource -> dependencies.
	// Returns nil if dependency tracking is not supported.
	GetDependencies() (map[string][]string, error)

	// Update upgrades the manager's resources to their latest versions,
	// skipping any that are locked to a specific version. Managers without
	// updateable resources return nil.
	Update() error

	// SaveAsGo generates Go code that declares the given resources.
	// This is used during the "save" command to persist system state.
	SaveAsGo(wanted []string) error
}

// implicitWanter is implemented by package managers whose resources may appear
// implicitly because a declared resource triggers them (e.g. a service activated
// by a declared socket).
type implicitWanter interface {
	ImplicitWanted() []string
}

// Callback is a function that can be executed before or after a package manager operation.
type Callback func()

// callbacks is the single registry for resource and command-phase callbacks.
var callbacks = struct {
	sync.RWMutex
	before map[string][]Callback
	after  map[string][]Callback
	phases map[CommandPhase][]Callback
}{
	before: make(map[string][]Callback),
	after:  make(map[string][]Callback),
	phases: make(map[CommandPhase][]Callback),
}

// Before registers a callback to be executed before the given resource name is synced.
func Before(resourceName ResourceName, callback Callback) {
	callbacks.Lock()
	defer callbacks.Unlock()
	callbacks.before[string(resourceName)] = append(callbacks.before[string(resourceName)], callback)
}

// After registers a callback to be executed after the given resource name is synced.
func After(resourceName ResourceName, callback Callback) {
	callbacks.Lock()
	defer callbacks.Unlock()
	callbacks.after[string(resourceName)] = append(callbacks.after[string(resourceName)], callback)
}

// ============================================================
// Command Lifecycle Events
// ============================================================

// CommandPhase represents a phase in the command lifecycle.
type CommandPhase string

// Available command lifecycle phases.
const (
	PhaseBeforeDiff   CommandPhase = "before-diff"
	PhaseAfterDiff    CommandPhase = "after-diff"
	PhaseBeforeSave   CommandPhase = "before-save"
	PhaseAfterSave    CommandPhase = "after-save"
	PhaseBeforeApply  CommandPhase = "before-apply"
	PhaseAfterApply   CommandPhase = "after-apply"
	PhaseBeforeUpdate CommandPhase = "before-update"
	PhaseAfterUpdate  CommandPhase = "after-update"
)

// OnCommand registers a callback to be executed during the given command phase.
func OnCommand(phase CommandPhase, callback Callback) {
	callbacks.Lock()
	defer callbacks.Unlock()
	callbacks.phases[phase] = append(callbacks.phases[phase], callback)
}

// runPhase runs all callbacks for a given command phase.
func runPhase(phase CommandPhase) {
	callbacks.RLock()
	cbs := callbacks.phases[phase]
	callbacks.RUnlock()

	if len(cbs) == 0 {
		return
	}

	slog.Debug(fmt.Sprintf("Executing command callbacks for %s (%d handlers)", phase, len(cbs)))
	runCallbackList(cbs, string(phase))
}

// callbackWhen selects which resource callback list to run.
type callbackWhen string

const (
	callbackBefore callbackWhen = "before"
	callbackAfter  callbackWhen = "after"
)

// runCallbacks runs the before or after callbacks registered for a resource.
// Callbacks may mutate systemd state, so the unit cache is dropped afterwards.
func runCallbacks(resourceName ResourceName, when callbackWhen) {
	callbacks.RLock()
	var cbs []Callback
	switch when {
	case callbackBefore:
		cbs = callbacks.before[string(resourceName)]
	case callbackAfter:
		cbs = callbacks.after[string(resourceName)]
	}
	callbacks.RUnlock()

	if len(cbs) == 0 {
		return
	}

	runCallbackList(cbs, string(when)+" "+string(resourceName))
	invalidateSystemd()
}

// runCallbackList runs callbacks in order, recovering panics so one handler
// cannot break the rest.
func runCallbackList(cbs []Callback, label string) {
	for i, cb := range cbs {
		slog.Debug(fmt.Sprintf("Running callback %d/%d for %s", i+1, len(cbs), label))

		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Warn(fmt.Sprintf("Callback %d panicked for %s: %v", i+1, label, r))
				}
			}()
			cb()
		}()
	}
}

// implicitWanted returns resources that are implicitly present because another
// declared resource triggers them (e.g. a service activated by a declared
// socket). These must never be uninstalled. Managers without implicit resources
// return nil.
func implicitWanted(pm packageManager) []string {
	if iw, ok := pm.(implicitWanter); ok {
		return iw.ImplicitWanted()
	}
	return nil
}

// unwanted returns installed resources that are neither explicitly
// wanted, implicitly wanted, nor kept as a dependency of a wanted resource.
func unwanted(pm packageManager, installed, wanted, implicit []string, keep map[string]bool) []string {
	var toUninstall []string
	for _, installedPkg := range installed {
		isWanted := lo.ContainsBy(wanted, func(w string) bool { return pm.Match(w, installedPkg) }) ||
			lo.ContainsBy(implicit, func(w string) bool { return pm.Match(w, installedPkg) })
		if !isWanted && !keep[installedPkg] {
			toUninstall = append(toUninstall, installedPkg)
		}
	}
	return toUninstall
}

// planInstall returns what to install and mark, plus the installed snapshot.
func planInstall(pm packageManager, wanted []string) (install, mark, installed []string, err error) {
	installed, err = pm.ListInstalled()
	if err != nil {
		return nil, nil, nil, err
	}
	explicit, err := pm.ListExplicit()
	if err != nil {
		return nil, nil, nil, err
	}
	install = subtract(pm, wanted, installed)
	mark = intersect(pm, subtract(pm, wanted, explicit), installed)
	return install, mark, installed, nil
}

// planUninstall refreshes installed state and returns resources no longer wanted.
func planUninstall(pm packageManager, wanted []string) ([]string, error) {
	deps, err := pm.GetDependencies()
	if err != nil {
		return nil, err
	}
	installed, err := pm.ListInstalled()
	if err != nil {
		return nil, err
	}
	return unwantedFor(pm, wanted, installed, deps), nil
}

// planUninstallFrom is planUninstall with a pre-fetched installed snapshot.
func planUninstallFrom(pm packageManager, wanted, installed []string) ([]string, error) {
	deps, err := pm.GetDependencies()
	if err != nil {
		return nil, err
	}
	return unwantedFor(pm, wanted, installed, deps), nil
}

// unwantedFor applies dependency-aware keep rules to a wanted/installed pair.
func unwantedFor(pm packageManager, wanted, installed []string, deps map[string][]string) []string {
	keep := keepPackages(wanted, deps)
	return unwanted(pm, installed, wanted, implicitWanted(pm), keep)
}

// syncMgr syncs the system state with wanted packages.
// It installs missing packages, marks implicit packages as explicit, and optionally removes unwanted ones.
func syncMgr(pm packageManager, wanted []string) error {
	rn := pm.ResourceName()

	toInstall, toMark, _, err := planInstall(pm, wanted)
	if err != nil {
		return err
	}
	if len(toMark) > 0 {
		slog.Info("Marking "+string(rn)+" as explicit", "count", len(toMark))
		if err := pm.MarkExplicit(toMark); err != nil {
			return err
		}
	}
	if len(toInstall) > 0 {
		slog.Info("Installing "+string(rn), "count", len(toInstall))
		if err := pm.Install(toInstall); err != nil {
			return err
		}
	}

	toUninstall, err := planUninstall(pm, wanted)
	if err != nil {
		return err
	}
	if len(toUninstall) == 0 {
		logSuccess(string(rn))
		return nil
	}
	slog.Info("Found unnecessary "+string(rn), "count", len(toUninstall), string(rn), toUninstall)
	confirm, err := askYesNo("Do you want to uninstall these " + string(rn) + "?")
	if err != nil {
		slog.Warn("Failed to confirm removal, skipping", "resource", string(rn), "error", err)
		return nil
	}
	if !confirm {
		slog.Info("Skipping " + string(rn) + " removal")
		return nil
	}
	slog.Warn("Uninstalling "+string(rn), "count", len(toUninstall))
	if err := pm.Uninstall(toUninstall); err != nil {
		return err
	}
	logSuccess(string(rn))
	return nil
}

// diffMgr shows what would change without making changes.
// This is used by the "diff" command to preview operations.
func diffMgr(pm packageManager, wanted []string) error {
	rn := pm.ResourceName()

	toInstall, toMark, installed, err := planInstall(pm, wanted)
	if err != nil {
		return err
	}
	toUninstall, err := planUninstallFrom(pm, wanted, installed)
	if err != nil {
		return err
	}
	if len(toInstall) == 0 && len(toMark) == 0 && len(toUninstall) == 0 {
		logSuccess(string(rn))
		return nil
	}

	infoIf(len(toInstall) > 0, "Would install "+string(rn), "count", len(toInstall), "items", toInstall)
	infoIf(len(toMark) > 0, "Would mark "+string(rn)+" as explicit", "count", len(toMark), "items", toMark)

	// Show detailed uninstall preview for system files
	if rn == ResourceSystemFiles && len(toUninstall) > 0 {
		if sf, ok := pm.(systemFiles); ok {
			preview := sf.UninstallPreview(toUninstall)
			for _, path := range toUninstall {
				action := preview[path]
				slog.Info("Would uninstall "+string(rn), "path", path, "action", action)
			}
		}
	} else {
		infoIf(len(toUninstall) > 0, "Would uninstall "+string(rn), "count", len(toUninstall), "items", toUninstall)
	}
	return nil
}
