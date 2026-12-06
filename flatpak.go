package fest

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/emad-elsaid/types"
)

var wantedFlatpak []string

// Flatpak declares desired flatpak applications (by application ID).
// Applications are installed from Flathub by default.
//
// Example:
//
//	fest.Flatpak(
//	    "com.slack.Slack",
//	    "com.github.tchx84.Flatseal",
//	    "org.mozilla.firefox",
//	)
func Flatpak(apps ...string) {
	var valid []string
	for _, app := range apps {
		if strings.TrimSpace(app) != "" {
			valid = append(valid, app)
		}
	}
	addUnique(&wantedFlatpak, valid...)
}

type flatpak struct{}

func (f flatpak) Wanted() []string { return slices.Clone(wantedFlatpak) }

func (f flatpak) ResourceName() ResourceName   { return ResourceFlatpak }
func (f flatpak) Match(want, have string) bool { return want == have }

func (f flatpak) ListInstalled() ([]string, error) {
	if missingCmd("flatpak") {
		return []string{}, nil
	}

	stdout, err := types.Cmd("flatpak", "list", "--app", "--columns=application").StdoutErr()
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(stdout) == "" {
		return []string{}, nil
	}

	var apps []string
	for line := range strings.SplitSeq(strings.TrimSpace(stdout), "\n") {
		app := strings.TrimSpace(line)
		if app != "" {
			apps = append(apps, app)
		}
	}
	return uniq(apps), nil
}

func (f flatpak) Install(apps []string) error {
	if skipMissingCmd("flatpak") {
		return nil
	}

	for _, app := range apps {
		slog.Info("Installing flatpak app", "app", app)
		// Install from flathub by default, with -y to auto-confirm
		if err := types.Cmd("flatpak", "install", "-y", "flathub", app).Interactive().Error(); err != nil {
			return fmt.Errorf("failed to install flatpak app %s: %w", app, err)
		}
	}
	return nil
}

func (f flatpak) Uninstall(apps []string) error {
	if skipMissingCmd("flatpak") {
		return nil
	}

	for _, app := range apps {
		slog.Info("Uninstalling flatpak app", "app", app)
		if err := types.Cmd("flatpak", "uninstall", "-y", app).Interactive().Error(); err != nil {
			return fmt.Errorf("failed to uninstall flatpak app %s: %w", app, err)
		}
	}
	return nil
}

func (f flatpak) Update() error {
	if skipMissingCmd("flatpak") {
		return nil
	}

	// Flatpak apps are never version-locked, so every installed app is updated.
	slog.Info("Updating flatpak apps")
	if err := types.Cmd("flatpak", "update", "-y").Interactive().Error(); err != nil {
		return fmt.Errorf("failed to update flatpak apps: %w", err)
	}
	return nil
}

func (f flatpak) SaveAsGo(wanted []string) error {
	return saveAsGo(f, wanted, nil, "flatpak.go", "Flatpak", nil)
}
