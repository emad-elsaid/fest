package fest

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	pacmanconf "github.com/Morganamilo/go-pacmanconf"

	"github.com/emad-elsaid/fest/alpm"
	"github.com/emad-elsaid/types"
)

var (
	wantedIgnoredPackages []string
	pacmanConfPath        = alpm.DefaultConfigPath
)

// IgnorePackage declares pacman packages to skip during upgrades, keeping them
// at their current version. Entries are consolidated into one IgnorePkg line
// in /etc/pacman.conf, with a .fest.bak backup written alongside.
//
// Example:
//
//	fest.IgnorePackage("linux", "docker")
func IgnorePackage(pkgs ...string) {
	var valid []string
	for _, pkg := range pkgs {
		if pkg = strings.TrimSpace(pkg); pkg == "" || strings.ContainsAny(pkg, " \t\n\r") {
			continue
		}
		valid = append(valid, pkg)
	}
	addUnique(&wantedIgnoredPackages, valid...)
}

type pacmanIgnore struct{}

func (p pacmanIgnore) ResourceName() ResourceName   { return ResourcePacmanIgnore }
func (p pacmanIgnore) Wanted() []string             { return slices.Clone(wantedIgnoredPackages) }
func (p pacmanIgnore) Match(want, have string) bool { return want == have }

// ListInstalled reads the IgnorePkg entries of the main pacman.conf only,
// mirroring exactly what sync() can edit. Entries supplied via Include
// directives are invisible here on purpose: fest never touches them.
func (p pacmanIgnore) ListInstalled() ([]string, error) {
	text, err := os.ReadFile(pacmanConfPath)
	if err != nil {
		return nil, err
	}
	conf, err := pacmanconf.Parse(string(text))
	if err != nil {
		return nil, err
	}

	var installed []string
	for _, value := range conf.IgnorePkg {
		installed = append(installed, strings.Fields(value)...)
	}
	return installed, nil
}

// sync converges the IgnorePkg entries of pacman.conf to the declared ones.
func (p pacmanIgnore) sync() error {
	text, err := os.ReadFile(pacmanConfPath)
	if err != nil {
		return err
	}

	newText, err := setIgnorePkgLine(string(text), p.Wanted())
	if err != nil {
		return err
	}
	if newText == string(text) {
		return nil
	}
	if err := validateIgnorePkg(newText, p.Wanted()); err != nil {
		return err
	}

	if installed, err := p.ListInstalled(); err == nil {
		if dropped := subtract(p, installed, p.Wanted()); len(dropped) > 0 {
			slog.Warn("Dropping pins not declared with fest.IgnorePackage", "packages", dropped)
		}
	}
	if optionsHasInclude(string(text)) {
		slog.Warn("pacman.conf [options] includes other files; IgnorePkg entries there are not managed by fest")
	}

	slog.Info("Updating IgnorePkg in pacman.conf", "packages", p.Wanted())
	bak := pacmanConfPath + ".fest.bak"
	if err := types.Sudo("cp", pacmanConfPath, bak).Interactive().Error(); err != nil {
		return fmt.Errorf("failed to back up %s: %w", pacmanConfPath, err)
	}
	return deployText(newText, pacmanConfPath, 0644)
}

func (p pacmanIgnore) Install(pkgs []string) error {
	return p.sync()
}

func (p pacmanIgnore) Uninstall(pkgs []string) error {
	return p.sync()
}

// Update enforces the declared IgnorePkg before pacman's own upgrade pass.
// Without any declaration it leaves pacman.conf alone: converging to empty
// would silently strip pins the user maintains by hand.
func (p pacmanIgnore) Update() error {
	if len(p.Wanted()) == 0 {
		return nil
	}
	return p.sync()
}

// UninstallPreview describes what happens to each pin that is no longer declared.
func (p pacmanIgnore) UninstallPreview(pkgs []string) map[string]string {
	preview := make(map[string]string, len(pkgs))
	for _, pkg := range pkgs {
		preview[pkg] = "remove pin from pacman.conf"
	}
	return preview
}

// optionsHasInclude reports whether the [options] section pulls in other files.
func optionsHasInclude(text string) bool {
	inOptions := false
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if isSectionHeader(trimmed) {
			inOptions = trimmed == "[options]"
			continue
		}
		if inOptions {
			if key, _, ok := strings.Cut(trimmed, "="); ok && strings.EqualFold(strings.TrimSpace(key), "Include") {
				return true
			}
		}
	}
	return false
}

func (p pacmanIgnore) SaveAsGo(wanted []string) error {
	return saveAsGo(p, wanted, nil, "ignored_packages.go", "IgnorePackage", nil)
}

// setIgnorePkgLine rewrites text so [options] declares exactly pkgs as
// IgnorePkg, consolidated into one line; every other line is preserved.
func setIgnorePkgLine(text string, pkgs []string) (string, error) {
	lines := strings.Split(text, "\n")

	hasOptions, hasIgnore := false, false
	inOptions := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isSectionHeader(trimmed) {
			inOptions = trimmed == "[options]"
			if inOptions {
				hasOptions = true
			}
			continue
		}
		if inOptions && isIgnorePkgLine(trimmed) {
			hasIgnore = true
		}
	}

	if !hasOptions {
		return "", errors.New("no [options] section found in pacman.conf")
	}

	replacement := ""
	if len(pkgs) > 0 {
		replacement = "IgnorePkg = " + strings.Join(pkgs, " ")
	}

	var out []string
	seenIgnore := false
	inserted := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if isSectionHeader(trimmed) {
			out = append(out, line)
			if trimmed == "[options]" && !hasIgnore && !inserted && replacement != "" {
				out = append(out, replacement)
				inserted = true
			}
			continue
		}

		if inOptionsSection(out) && isIgnorePkgLine(trimmed) {
			// Replace the first IgnorePkg line, drop any further ones.
			if !seenIgnore && replacement != "" {
				out = append(out, replacement)
			}
			seenIgnore = true
			continue
		}

		out = append(out, line)
	}
	return strings.Join(out, "\n"), nil
}

// inOptionsSection reports whether the lines written so far ended inside [options].
func inOptionsSection(written []string) bool {
	for i := len(written) - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(written[i])
		if isSectionHeader(trimmed) {
			return trimmed == "[options]"
		}
	}
	return false
}

func isSectionHeader(trimmed string) bool {
	return strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")
}

func isIgnorePkgLine(trimmed string) bool {
	key, _, ok := strings.Cut(trimmed, "=")
	return ok && strings.EqualFold(strings.TrimSpace(key), "IgnorePkg")
}

// validateIgnorePkg refuses to deploy a pacman.conf whose parsed IgnorePkg does not equal pkgs.
func validateIgnorePkg(text string, pkgs []string) error {
	conf, err := pacmanconf.Parse(text)
	if err != nil {
		return fmt.Errorf("generated pacman.conf does not parse: %w", err)
	}

	var got []string
	for _, value := range conf.IgnorePkg {
		got = append(got, strings.Fields(value)...)
	}
	slices.Sort(got)
	want := slices.Clone(pkgs)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		return fmt.Errorf("generated IgnorePkg %v does not match the declaration %v", got, want)
	}
	return nil
}
