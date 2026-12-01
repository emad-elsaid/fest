// Package fest provides a declarative system configuration management framework for Arch Linux.
//
// It allows you to declare your system state (packages, services, files) and synchronizes the actual
// system state to match. The package supports various resource types including pacman packages,
// flatpak apps, npm packages, Go packages, Ruby gems, systemd services, user groups, system files,
// and dotfile management via a built-in GNU Stow-compatible implementation.
package fest

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/emad-elsaid/types"
	"github.com/manifoldco/promptui"
	"github.com/samber/lo"
)

// commandExists reports whether name is on PATH.
func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// listCache memoizes the result of an expensive ListInstalled scan so that a
// manager's ListInstalled and ListExplicit (which delegates to it) do not
// repeat the same work within a single command. Managers invalidate it after
// any mutation so subsequent scans stay fresh.
type listCache struct {
	sync.Mutex
	result []string
	cached bool
}

// getOrSet returns the cached result when present; otherwise it computes it
// with fn, caches the result on success, and returns it. Errors from fn are
// returned without caching so a later call retries.
func (c *listCache) getOrSet(fn func() ([]string, error)) ([]string, error) {
	c.Lock()
	if c.cached {
		result := c.result
		c.Unlock()
		return result, nil
	}
	c.Unlock()

	result, err := fn()
	if err != nil {
		return nil, err
	}

	c.Lock()
	c.result = result
	c.cached = true
	c.Unlock()
	return result, nil
}

// invalidate drops the cached result after a mutation (install/uninstall).
func (c *listCache) invalidate() {
	c.Lock()
	defer c.Unlock()
	c.result = nil
	c.cached = false
}

// addUnique appends items to target slice, skipping duplicates already present in the slice.
func addUnique(target *[]string, items ...string) {
	*target = lo.Uniq(append(*target, items...))
}

// askYesNo prompts the user with a yes/no question and returns the boolean result.
func askYesNo(question string) (bool, error) {
	prompt := promptui.Select{
		Label: question,
		Items: []string{"No", "Yes"},
	}
	idx, _, err := prompt.Run()
	return idx == 1, err
}

// subtract returns elements in slice1 that are not in slice2, using the package manager's Match function.
func subtract(pm packageManager, slice1, slice2 []string) []string {
	return lo.Reject(slice1, func(want string, _ int) bool {
		return lo.ContainsBy(slice2, func(have string) bool { return pm.Match(want, have) })
	})
}

// intersect returns elements that appear in both slice1 and slice2, using the package manager's Match function.
func intersect(pm packageManager, slice1, slice2 []string) []string {
	return lo.Filter(slice1, func(want string, _ int) bool {
		return lo.ContainsBy(slice2, func(have string) bool { return pm.Match(want, have) })
	})
}

// getKeepPackages returns a map of packages to keep based on wanted packages and their dependencies.
// This recursively marks all dependencies of wanted packages as packages to keep.
func getKeepPackages(wanted []string, deps map[string][]string) map[string]bool {
	keep := make(map[string]bool)
	var mark func(string)
	mark = func(pkg string) {
		if keep[pkg] {
			return
		}
		keep[pkg] = true
		for _, dep := range deps[pkg] {
			mark(dep)
		}
	}
	for _, pkg := range wanted {
		mark(pkg)
	}
	return keep
}

// requireDir checks if a directory exists, fatally exiting if it doesn't.
func requireDir(path string) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		fatal("Directory does not exist", "path", path)
	}
}

// splitVer splits a package@version string into package and version parts.
// Returns empty version string if no @ is found.
func splitVer(pkg string) (name, ver string) {
	if idx := strings.LastIndex(pkg, "@"); idx != -1 {
		return pkg[:idx], pkg[idx+1:]
	}
	return pkg, ""
}

// splitNpmVer splits an npm package@version string, handling scoped packages (@scope/name@version).
// For scoped packages like @scope/name@1.0.0, it correctly identifies the version separator.
func splitNpmVer(pkg string) (name, ver string) {
	searchStart := 0
	if strings.HasPrefix(pkg, "@") {
		// For scoped packages, find the slash first, then search for @ after it
		slashIdx := strings.Index(pkg, "/")
		if slashIdx != -1 {
			searchStart = slashIdx + 1
		} else {
			// Malformed scoped package (no slash) - treat as regular
			searchStart = 1
		}
	}
	if idx := strings.Index(pkg[searchStart:], "@"); idx != -1 {
		actualIdx := searchStart + idx
		return pkg[:actualIdx], pkg[actualIdx+1:]
	}
	return pkg, ""
}

// matchWithVersion compares two versioned packages using the provided split function.
// Returns true if names match and either version is empty, "latest", or versions match.
func matchWithVersion(want, have string, splitFn func(string) (string, string)) bool {
	wantName, wantVer := splitFn(want)
	haveName, haveVer := splitFn(have)
	if wantName != haveName {
		return false
	}
	wantVer, haveVer = strings.TrimSpace(wantVer), strings.TrimSpace(haveVer)
	return wantVer == "" || wantVer == "latest" || haveVer == "" || haveVer == "latest" || wantVer == haveVer
}

// isVersionLocked returns true when a version is an explicit pin or constraint
// rather than empty or "latest". Locked resources must not be updated by the
// update command so a declared version stays in effect.
func isVersionLocked(ver string) bool {
	ver = strings.TrimSpace(ver)
	return ver != "" && ver != "latest"
}

// saveAsGoFile generates a Go source file that calls the given function with the provided items.
// This is used during the "save" operation to persist system state as declarative Go code.
func saveAsGoFile(filename, funcName string, items []string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "package main\n\nimport \"github.com/emad-elsaid/fest\"\n\n")
	fmt.Fprintf(&b, "func init() {\n\tfest.%s(\n", funcName)
	for _, item := range items {
		fmt.Fprintf(&b, "\t\t%q,\n", item)
	}
	b.WriteString("\t)\n}\n")
	return os.WriteFile("save_"+filename, []byte(b.String()), 0644)
}

// systemdUnitCache memoizes enabled unit files for one systemd scope.
type systemdUnitCache struct {
	mu     sync.Mutex
	user   bool
	units  map[string][]string
	cached bool
	err    error
}

// list returns the enabled units of the given type.
func (c *systemdUnitCache) list(unitType string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.cached {
		c.units, c.err = listEnabledUnits(c.user)
		c.cached = c.err == nil
	}
	if c.err != nil {
		return nil, c.err
	}

	return c.units[unitType], nil
}

// invalidate drops the cached result.
func (c *systemdUnitCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.units = nil
	c.cached = false
	c.err = nil
}

var systemdUnitCaches = map[bool]*systemdUnitCache{
	false: {user: false},
	true:  {user: true},
}

// invalidateSystemdCaches drops cached unit lists for both scopes.
func invalidateSystemdCaches() {
	for _, cache := range systemdUnitCaches {
		cache.invalidate()
	}
}

// listSystemdUnits returns enabled systemd units of the given type.
// If user is true, lists user units; otherwise lists system units.
func listSystemdUnits(unitType string, user bool) ([]string, error) {
	return systemdUnitCaches[user].list(unitType)
}

// systemdUnitsFromSystemctl forces the systemctl source, used by tests.
var systemdUnitsFromSystemctl bool

// knownUnitTypes are the systemd unit types fest manages.
var knownUnitTypes = map[string]struct{}{
	"service": {},
	"socket":  {},
	"timer":   {},
}

// errNoUnitConfigDirs means no systemd config dir was found.
var errNoUnitConfigDirs = errors.New("no systemd config dirs found")

// listEnabledUnits lists enabled unit files for a scope, grouped by unit type.
func listEnabledUnits(user bool) (map[string][]string, error) {
	if !systemdUnitsFromSystemctl {
		units, err := enabledUnitsFromDisk(user)
		if err == nil {
			return units, nil
		}

		slog.Debug("Falling back to systemctl list-unit-files", "error", err)
	}
	return enabledUnitsFromSystemctl(user)
}

// enabledUnitsFromDisk reads systemd enablement symlinks directly.
func enabledUnitsFromDisk(user bool) (map[string][]string, error) {
	return enabledUnitsInDirs(unitConfigDirs(user), unitFilePathDirs(user))
}

// enabledUnitsInDirs collects enabled units from systemd config dirs.
func enabledUnitsInDirs(configDirs, unitDirs []string) (map[string][]string, error) {
	units := make(map[string][]string, 4)
	seen := make(map[string]struct{})

	add := func(base string) {
		name, unitType := splitUnitName(base)
		if _, ok := knownUnitTypes[unitType]; !ok {
			return
		}
		if unitMasked(configDirs, base) {
			return
		}

		key := unitType + "/" + name
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		units[unitType] = append(units[unitType], name)
	}

	// addWants treats a .wants/.requires link as enabling its target.
	addWants := func(link string) {
		info, err := os.Stat(link)
		if err != nil || info.IsDir() {
			return
		}
		target, err := os.Readlink(link)
		if err != nil {
			return
		}
		add(filepath.Base(target))
	}

	// addAlias treats a config-dir symlink as enabling a unit in a unit dir.
	addAlias := func(link string) {
		target, err := filepath.EvalSymlinks(link)
		if err != nil || !inDirs(target, unitDirs) {
			return
		}
		add(filepath.Base(target))
	}

	// scanWants records the symlinks inside one .wants/.requires dir.
	scanWants := func(dir string) {
		links, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, want := range links {
			if want.Type()&fs.ModeSymlink != 0 {
				addWants(filepath.Join(dir, want.Name()))
			}
		}
	}

	found := false
	for _, dir := range configDirs {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found = true

		for _, entry := range entries {
			link := filepath.Join(dir, entry.Name())
			if entry.Type()&fs.ModeSymlink != 0 {
				if isWantsDir(entry.Name()) {
					scanWants(link)
				} else {
					addAlias(link)
				}
				continue
			}
			if entry.IsDir() && isWantsDir(entry.Name()) {
				scanWants(link)
			}
		}
	}

	if !found {
		return nil, errNoUnitConfigDirs
	}
	return units, nil
}

// unitMasked reports whether unit is masked in one of configDirs.
func unitMasked(configDirs []string, unit string) bool {
	for _, dir := range configDirs {
		path := filepath.Join(dir, unit)
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		if target, err := filepath.EvalSymlinks(path); err == nil && target == "/dev/null" {
			return true
		}
	}
	return false
}

// enabledUnitsFromSystemctl asks systemctl which units are enabled.
func enabledUnitsFromSystemctl(user bool) (map[string][]string, error) {
	args := []string{"list-unit-files", "--state=enabled", "--no-legend"}
	if user {
		args = append([]string{"--user"}, args...)
	}

	stdout, err := types.Cmd("systemctl", args...).StdoutErr()
	if strings.TrimSpace(stdout) == "" {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, err
	}

	units := make(map[string][]string, 4)
	for line := range strings.SplitSeq(strings.TrimSpace(stdout), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] == "static" {
			continue
		}

		name, unitType := splitUnitName(fields[0])
		if _, ok := knownUnitTypes[unitType]; !ok {
			continue
		}
		units[unitType] = append(units[unitType], name)
	}

	return units, nil
}

// unitConfigDirs returns the dirs where systemd enablement symlinks live.
func unitConfigDirs(user bool) []string {
	if !user {
		return []string{"/etc/systemd/system", "/run/systemd/system"}
	}

	var dirs []string
	if config, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(config, "systemd", "user"))
	}

	if runtime := os.Getenv("XDG_RUNTIME_DIR"); runtime != "" {
		dirs = append(dirs, filepath.Join(runtime, "systemd", "user"))
	} else {
		dirs = append(dirs, filepath.Join("/run/user", strconv.Itoa(os.Getuid()), "systemd", "user"))
	}

	return append(dirs, "/etc/systemd/user")
}

// unitFilePathDirs returns the dirs that hold actual unit files.
func unitFilePathDirs(user bool) []string {
	dirs := unitConfigDirs(user)
	if user {
		return append(dirs, "/usr/local/lib/systemd/user", "/usr/lib/systemd/user")
	}
	return append(dirs, "/usr/local/lib/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system")
}

// isWantsDir reports whether name is a systemd .wants or .requires dir.
func isWantsDir(name string) bool {
	return strings.HasSuffix(name, ".wants") || strings.HasSuffix(name, ".requires")
}

// inDirs reports whether path lives directly in one of dirs.
func inDirs(path string, dirs []string) bool {
	return lo.Contains(dirs, filepath.Dir(path))
}

// splitUnitName splits "foo.service" into "foo" and "service".
func splitUnitName(unit string) (name, unitType string) {
	if dot := strings.LastIndexByte(unit, '.'); dot > 0 && dot < len(unit)-1 {
		return unit[:dot], unit[dot+1:]
	}
	return unit, ""
}
