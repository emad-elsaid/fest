package fest

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/emad-elsaid/types"
)

const ResourceNpmPackages ResourceName = "NPM packages"

var (
	wantedNpmPackages []string
	npmListCache      listCache
)

// NpmPackage declares global npm packages to install.
// Supports version pinning using @version syntax.
// Handles scoped packages correctly (e.g., @vue/cli).
//
// Example:
//
//	fest.NpmPackage(
//	    "typescript",
//	    "@vue/cli",
//	    "eslint@8.50.0",  // Pin to specific version
//	)
func NpmPackage(pkgs ...string) {
	// Validate and filter out empty/whitespace-only packages
	valid := make([]string, 0, len(pkgs))
	for _, pkg := range pkgs {
		pkg = strings.TrimSpace(pkg)
		if pkg != "" {
			valid = append(valid, pkg)
		}
	}
	addUnique(&wantedNpmPackages, valid...)
}

type npmPackages struct{}

func (n npmPackages) Wanted() []string     { return wantedNpmPackages }
func (n npmPackages) ResourceName() string { return string(ResourceNpmPackages) }

func (n npmPackages) Match(want, have string) bool {
	wantName, wantVer := splitNpmVer(want)
	haveName, haveVer := splitNpmVer(have)
	if wantName != haveName {
		return false
	}
	// Don't trim whitespace from versions - they indicate malformed input
	return wantVer == "" || wantVer == "latest" || haveVer == "" || haveVer == "latest" || wantVer == haveVer
}

type npmListOutput struct {
	Dependencies map[string]struct {
		Version string `json:"version"`
	} `json:"dependencies"`
}

func (n npmPackages) ListInstalled() ([]string, error) {
	return npmListCache.getOrSet(func() ([]string, error) {
		if !commandExists("npm") {
			slog.Debug("npm is not installed or not available")
			return []string{}, nil
		}

		if packages, ok := npmPackagesFromDisk(); ok {
			return packages, nil
		}

		stdout, err := types.Cmd("npm", "list", "-g", "--depth=0", "--json").StdoutErr()
		if err != nil {
			// npm list returns non-zero if there are issues, but still outputs JSON.
			// Empty output with an error means npm is missing or unavailable, which
			// we treat as an empty install rather than a hard failure.
			if stdout == "" {
				slog.Debug("npm is not installed or not available")
				return []string{}, nil
			}
		}

		var output npmListOutput
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			return nil, fmt.Errorf("failed to parse npm list output: %w", err)
		}

		var packages []string
		for name, info := range output.Dependencies {
			packages = append(packages, name+"@"+info.Version)
		}
		return packages, nil
	})
}

// npmPackagesFromDisk reads node_modules directly, falling back to false.
func npmPackagesFromDisk() ([]string, bool) {
	root, ok := npmGlobalRoot()
	if !ok {
		return nil, false
	}

	packages, err := readNpmPackages(root)
	if err != nil {
		return nil, false
	}
	return packages, true
}

// npmGlobalRoot resolves npm's global node_modules directory.
func npmGlobalRoot() (string, bool) {
	if prefix := npmConfiguredPrefix(); prefix != "" {
		return existingDir(filepath.Join(prefix, "lib", "node_modules"))
	}

	prefix, ok := npmPrefixFromExecutable()
	if !ok {
		return "", false
	}
	return existingDir(filepath.Join(prefix, "lib", "node_modules"))
}

// npmConfiguredPrefix reads npm's prefix from env and config files.
func npmConfiguredPrefix() string {
	for _, key := range []string{"NPM_CONFIG_PREFIX", "npm_config_prefix"} {
		if prefix := os.Getenv(key); prefix != "" {
			return expandHome(prefix)
		}
	}

	configs := []string{}
	if userConfig := os.Getenv("NPM_CONFIG_USERCONFIG"); userConfig != "" {
		configs = append(configs, userConfig)
	} else if home, err := os.UserHomeDir(); err == nil {
		configs = append(configs, filepath.Join(home, ".npmrc"))
	}

	for _, config := range configs {
		if prefix := npmrcPrefix(config); prefix != "" {
			return expandHome(prefix)
		}
	}
	return ""
}

// npmPrefixFromExecutable derives npm's prefix from its install location.
func npmPrefixFromExecutable() (string, bool) {
	npmPath, err := exec.LookPath("npm")
	if err != nil {
		return "", false
	}

	resolved, err := filepath.EvalSymlinks(npmPath)
	if err != nil {
		resolved = npmPath
	}

	if prefix, _, ok := strings.Cut(resolved, "/lib/node_modules/"); ok && prefix != "" {
		return prefix, true
	}
	if filepath.Base(resolved) == "npm-cli.js" || filepath.Base(resolved) == "npm" {
		bin := filepath.Dir(resolved)
		if filepath.Base(bin) == "bin" {
			return filepath.Dir(bin), true
		}
	}
	return "", false
}

// npmrcPrefix returns the prefix configured in an npmrc file.
func npmrcPrefix(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}

		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "prefix" {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"'`)
	}
	return ""
}

// expandHome replaces a leading ~ with the user's home directory.
func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if path == "~" {
		return home
	}
	return filepath.Join(home, path[2:])
}

// existingDir returns dir when it is a directory.
func existingDir(dir string) (string, bool) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return dir, true
}

// readNpmPackages lists name@version for each package in a node_modules dir.
func readNpmPackages(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	var packages []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}

		if strings.HasPrefix(name, "@") {
			packages = append(packages, readNpmScope(filepath.Join(root, name), name)...)
			continue
		}

		if pkg, ok := readNpmPackage(filepath.Join(root, name), name); ok {
			packages = append(packages, pkg)
		}
	}
	return packages, nil
}

// readNpmScope lists the packages inside a scoped node_modules directory.
func readNpmScope(dir, scope string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var packages []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := scope + "/" + entry.Name()
		if pkg, ok := readNpmPackage(filepath.Join(dir, entry.Name()), name); ok {
			packages = append(packages, pkg)
		}
	}
	return packages
}

// readNpmPackage returns name@version from a package's package.json.
func readNpmPackage(dir, fallbackName string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", false
	}

	var meta struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &meta) != nil || meta.Version == "" {
		return "", false
	}

	name := meta.Name
	if name == "" {
		name = fallbackName
	}
	return name + "@" + meta.Version, true
}

func (n npmPackages) ListExplicit() ([]string, error) {
	return n.ListInstalled()
}

func (n npmPackages) Install(pkgs []string) error {
	defer npmListCache.invalidate()

	if !commandExists("npm") {
		slog.Warn("npm is not installed, skipping npm package installation")
		return nil
	}

	for _, pkg := range pkgs {
		// Validate package name is not empty/whitespace
		if strings.TrimSpace(pkg) == "" {
			return fmt.Errorf("invalid npm package: empty or whitespace-only name")
		}

		installPkg := pkg
		if _, ver := splitNpmVer(pkg); ver == "" {
			installPkg = pkg + "@latest"
		}

		slog.Info("Installing npm package", "package", installPkg)
		if err := types.Cmd("npm", "install", "-g", installPkg).Interactive().Error(); err != nil {
			return err
		}
	}
	return nil
}

func (n npmPackages) Uninstall(pkgs []string) error {
	defer npmListCache.invalidate()

	if !commandExists("npm") {
		return nil
	}

	for _, pkg := range pkgs {
		// Validate package name is not empty/whitespace
		if strings.TrimSpace(pkg) == "" {
			return fmt.Errorf("invalid npm package: empty or whitespace-only name")
		}

		pkgName, _ := splitNpmVer(pkg)

		slog.Info("Uninstalling npm package", "package", pkgName)
		if err := types.Cmd("npm", "uninstall", "-g", pkgName).Interactive().Error(); err != nil {
			return err
		}
	}
	return nil
}

func (n npmPackages) MarkExplicit([]string) error                   { return nil }
func (n npmPackages) GetDependencies() (map[string][]string, error) { return nil, nil }

func (n npmPackages) Update() error {
	defer npmListCache.invalidate()

	if !commandExists("npm") {
		slog.Warn("npm is not installed, skipping npm package update")
		return nil
	}

	var toUpdate []string
	for _, pkg := range n.Wanted() {
		if _, ver := splitNpmVer(pkg); isVersionLocked(ver) {
			slog.Debug("skipping version-locked npm package", "package", pkg)
			continue
		}
		toUpdate = append(toUpdate, pkg)
	}
	if len(toUpdate) == 0 {
		slog.Info("No npm packages to update")
		return nil
	}

	slog.Info("Updating npm packages", "count", len(toUpdate))
	for _, pkg := range toUpdate {
		installPkg := pkg
		if _, ver := splitNpmVer(pkg); ver == "" {
			installPkg = pkg + "@latest"
		}
		slog.Info("Updating npm package", "package", installPkg)
		if err := types.Cmd("npm", "install", "-g", installPkg).Interactive().Error(); err != nil {
			return err
		}
	}
	return nil
}

func (n npmPackages) SaveAsGo(wanted []string) error {
	installed, err := n.ListExplicit()
	if err != nil {
		return err
	}

	diff := subtract(n, installed, wanted)
	if len(diff) == 0 {
		logSuccess(string(ResourceNpmPackages))
		return nil
	}

	if err := saveAsGoFile("npm_packages.go", "NpmPackage", diff); err != nil {
		return err
	}
	logSuccess(string(ResourceNpmPackages), "file", "npm_packages.go", "count", len(diff))
	return nil
}
