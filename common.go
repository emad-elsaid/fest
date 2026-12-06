// Package fest provides a declarative system configuration management framework for Arch Linux.
//
// It allows you to declare your system state (packages, services, files) and synchronizes the actual
// system state to match. The package supports various resource types including pacman packages,
// flatpak apps, npm packages, Go packages, Ruby gems, systemd services, user groups, system files,
// and dotfile management via a built-in GNU Stow-compatible implementation.
package fest

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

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
// with fn, caches the result on success, and returns it. The lock is held for
// the whole computation so concurrent callers share a single scan. fn must not
// call back into the same cache or it will deadlock. Errors from fn are
// returned without caching so a later call retries.
func (c *listCache) getOrSet(fn func() ([]string, error)) ([]string, error) {
	c.Lock()
	defer c.Unlock()

	if c.cached {
		return c.result, nil
	}

	result, err := fn()
	if err != nil {
		return nil, err
	}

	c.result = result
	c.cached = true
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

// keepPackages returns a map of packages to keep based on wanted packages and their dependencies.
// This recursively marks all dependencies of wanted packages as packages to keep.
func keepPackages(wanted []string, deps map[string][]string) map[string]bool {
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

// matchVersion compares two versioned packages using the provided split function.
// Returns true if names match and either version is empty, "latest", or versions match.
func matchVersion(want, have string, splitFn func(string) (string, string)) bool {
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

// saveAsGo persists installed resources that are not already wanted. exclude
// drops resources that must never be declared (e.g. implicit systemd units);
// transform optionally rewrites each spec (e.g. to strip platform suffixes).
func saveAsGo(pm packageManager, wanted, exclude []string, file, funcName string, transform func(string) string) error {
	installed, err := pm.ListExplicit()
	if err != nil {
		return err
	}

	toSave := subtract(pm, installed, wanted)
	if len(exclude) > 0 {
		toSave = subtract(pm, toSave, exclude)
	}
	if transform != nil {
		var items []string
		for _, item := range toSave {
			addUnique(&items, transform(item))
		}
		toSave = items
	}
	if len(toSave) == 0 {
		logSuccess(string(pm.ResourceName()))
		return nil
	}

	if err := writeGoFile(file, funcName, toSave); err != nil {
		return err
	}
	logSuccess(string(pm.ResourceName()), "file", file, "count", len(toSave))
	return nil
}

// writeGoFile generates a Go source file that calls the given function with the provided items.
// This is used during the "save" operation to persist system state as declarative Go code.
func writeGoFile(filename, funcName string, items []string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "package main\n\nimport \"github.com/emad-elsaid/fest\"\n\n")
	fmt.Fprintf(&b, "func init() {\n\tfest.%s(\n", funcName)
	for _, item := range items {
		fmt.Fprintf(&b, "\t\t%q,\n", item)
	}
	b.WriteString("\t)\n}\n")
	return os.WriteFile("save_"+filename, []byte(b.String()), 0644)
}
