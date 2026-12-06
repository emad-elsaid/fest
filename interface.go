package fest

//go:generate go run ./cmd/gendocs

import (
	"fmt"
	"log/slog"
	"slices"
	"sync"
)

// ResourceName represents a resource type identifier used by managers.
type ResourceName string

// Manager is the minimal interface every resource manager implements.
// Optional capabilities are separate interfaces, type-asserted as needed.
type Manager interface {
	// ResourceName returns a human-readable identifier for this resource type.
	ResourceName() ResourceName

	// Wanted returns the desired resources declared by the user.
	Wanted() []string

	// Match reports whether want and have refer to the same resource.
	Match(want, have string) bool

	// ListInstalled returns all currently installed resources of this type.
	ListInstalled() ([]string, error)

	// Install installs the given resources.
	Install(pkgs []string) error

	// Uninstall removes the given resources.
	Uninstall(pkgs []string) error
}

// ExplicitLister is implemented by managers that tell explicitly requested resources apart from dependencies.
type ExplicitLister interface {
	// ListExplicit returns resources that were explicitly installed.
	ListExplicit() ([]string, error)
}

// ExplicitMarker marks resources as explicitly installed.
type ExplicitMarker interface {
	// MarkExplicit marks the given resources as explicitly installed.
	MarkExplicit(pkgs []string) error
}

// DependencyTracker exposes a resource -> dependencies graph.
type DependencyTracker interface {
	// GetDependencies returns a map of resource -> dependencies.
	GetDependencies() (map[string][]string, error)
}

// Updater upgrades a manager's unlocked resources to their latest versions.
type Updater interface {
	// Update upgrades resources, skipping any that are version-locked.
	Update() error
}

// GoSaver generates Go code declaring the given resources.
type GoSaver interface {
	// SaveAsGo persists installed resources so the save command can emit them.
	SaveAsGo(wanted []string) error
}

// ImplicitWanter is implemented by managers whose resources may appear implicitly because a declared resource triggers them (e.g. a service activated by a declared socket).
type ImplicitWanter interface {
	// ImplicitWanted returns resources implicitly present via other declared resources.
	ImplicitWanted() []string
}

// UninstallPreviewer describes what uninstalling each resource would do.
type UninstallPreviewer interface {
	// UninstallPreview maps each resource to a human-readable uninstall action.
	UninstallPreview(ops []string) map[string]string
}

// registeredMgrs are extra managers added with Register.
var (
	registerMu     sync.Mutex
	registeredMgrs []Manager
)

// Register adds a custom resource manager, synced after the built-in ones.
func Register(m Manager) {
	registerMu.Lock()
	defer registerMu.Unlock()
	registeredMgrs = append(registeredMgrs, m)
}

// Callback is a function executed before or after a manager operation.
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

// Before registers a callback to run before the given resource is synced.
func Before(resourceName ResourceName, callback Callback) {
	callbacks.Lock()
	defer callbacks.Unlock()
	callbacks.before[string(resourceName)] = append(callbacks.before[string(resourceName)], callback)
}

// After registers a callback to run after the given resource is synced.
func After(resourceName ResourceName, callback Callback) {
	callbacks.Lock()
	defer callbacks.Unlock()
	callbacks.after[string(resourceName)] = append(callbacks.after[string(resourceName)], callback)
}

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

// OnCommand registers a callback to run during the given command phase.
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

// runCallbackList runs callbacks in order, recovering panics so one handler cannot break the rest.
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

// explicitOf returns a manager's explicit resources, falling back to all installed ones.
func explicitOf(pm Manager) ([]string, error) {
	if el, ok := pm.(ExplicitLister); ok {
		return el.ListExplicit()
	}
	return pm.ListInstalled()
}

// depsOf returns a manager's dependency graph, or nil when unsupported.
func depsOf(pm Manager) (map[string][]string, error) {
	if dt, ok := pm.(DependencyTracker); ok {
		return dt.GetDependencies()
	}
	return nil, nil
}

// implicitWanted returns resources implicitly triggered by other declared resources; these must never be uninstalled.
func implicitWanted(pm Manager) []string {
	if iw, ok := pm.(ImplicitWanter); ok {
		return iw.ImplicitWanted()
	}
	return nil
}

// unwanted returns installed resources that are neither explicitly wanted, implicitly wanted, nor kept as a dependency of a wanted resource.
func unwanted(pm Manager, installed, wanted, implicit []string, keep map[string]bool) []string {
	var toUninstall []string
	for _, installedPkg := range installed {
		isWanted := slices.ContainsFunc(wanted, func(w string) bool { return pm.Match(w, installedPkg) }) ||
			slices.ContainsFunc(implicit, func(w string) bool { return pm.Match(w, installedPkg) })
		if !isWanted && !keep[installedPkg] {
			toUninstall = append(toUninstall, installedPkg)
		}
	}
	return toUninstall
}

// planInstall returns what to install and mark, plus the installed snapshot.
func planInstall(pm Manager, wanted []string) (install, mark, installed []string, err error) {
	installed, err = pm.ListInstalled()
	if err != nil {
		return nil, nil, nil, err
	}
	explicit, err := explicitOf(pm)
	if err != nil {
		return nil, nil, nil, err
	}
	install = subtract(pm, wanted, installed)
	mark = intersect(pm, subtract(pm, wanted, explicit), installed)
	return install, mark, installed, nil
}

// planUninstall refreshes installed state and returns resources no longer wanted.
func planUninstall(pm Manager, wanted []string) ([]string, error) {
	installed, err := pm.ListInstalled()
	if err != nil {
		return nil, err
	}
	return planUninstallFrom(pm, wanted, installed)
}

// planUninstallFrom is planUninstall with a pre-fetched installed snapshot.
func planUninstallFrom(pm Manager, wanted, installed []string) ([]string, error) {
	deps, err := depsOf(pm)
	if err != nil {
		return nil, err
	}
	return unwantedFor(pm, wanted, installed, deps), nil
}

// unwantedFor applies dependency-aware keep rules to a wanted/installed pair.
func unwantedFor(pm Manager, wanted, installed []string, deps map[string][]string) []string {
	keep := keepPackages(wanted, deps)
	return unwanted(pm, installed, wanted, implicitWanted(pm), keep)
}

// confirmRemoval is the uninstall confirmation prompt; tests stub it.
var confirmRemoval = askYesNo

// syncMgr syncs the system state with wanted resources: installs missing ones, marks implicit ones as explicit, and removes unwanted ones after confirmation.
func syncMgr(pm Manager, wanted []string) error {
	rn := pm.ResourceName()

	toInstall, toMark, _, err := planInstall(pm, wanted)
	if err != nil {
		return err
	}
	if len(toMark) > 0 {
		// A manager that lists explicit resources but cannot mark them would promise marks in diff and silently skip them in apply.
		marker, ok := pm.(ExplicitMarker)
		if !ok {
			slog.Warn("Cannot mark "+string(rn)+" as explicit: manager does not support marking", "count", len(toMark))
		} else {
			slog.Info("Marking "+string(rn)+" as explicit", "count", len(toMark))
			if err := marker.MarkExplicit(toMark); err != nil {
				return err
			}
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
	if previewer, ok := pm.(UninstallPreviewer); ok {
		preview := previewer.UninstallPreview(toUninstall)
		for _, item := range toUninstall {
			slog.Info("Unnecessary "+string(rn), "item", item, "action", preview[item])
		}
	} else {
		slog.Info("Found unnecessary "+string(rn), "count", len(toUninstall), string(rn), toUninstall)
	}
	confirm, err := confirmRemoval("Do you want to uninstall these " + string(rn) + "?")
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

// diffMgr previews what sync would change without touching the system; it reports whether anything differs.
func diffMgr(pm Manager, wanted []string) (bool, error) {
	rn := pm.ResourceName()

	toInstall, toMark, installed, err := planInstall(pm, wanted)
	if err != nil {
		return false, err
	}
	toUninstall, err := planUninstallFrom(pm, wanted, installed)
	if err != nil {
		return false, err
	}
	if len(toInstall) == 0 && len(toMark) == 0 && len(toUninstall) == 0 {
		logSuccess(string(rn))
		return false, nil
	}

	infoIf(len(toInstall) > 0, "Would install "+string(rn), "count", len(toInstall), "items", toInstall)
	infoIf(len(toMark) > 0, "Would mark "+string(rn)+" as explicit", "count", len(toMark), "items", toMark)

	// Managers that can preview uninstall actions get one log line per resource.
	if previewer, ok := pm.(UninstallPreviewer); ok && len(toUninstall) > 0 {
		preview := previewer.UninstallPreview(toUninstall)
		for _, path := range toUninstall {
			slog.Info("Would uninstall "+string(rn), "path", path, "action", preview[path])
		}
	} else {
		infoIf(len(toUninstall) > 0, "Would uninstall "+string(rn), "count", len(toUninstall), "items", toUninstall)
	}
	return true, nil
}
