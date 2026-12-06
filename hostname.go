package fest

import (
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/emad-elsaid/types"
)

var (
	wantedHostname string
	hostnamePath   = "/etc/hostname"
)

// setHostname applies the persistent hostname; tests stub it.
var setHostname = func(name string) error {
	return types.Sudo("hostnamectl", "set-hostname", name).Interactive().Error()
}

// Hostname declares the persistent system hostname.
//
// Example:
//
//	fest.Hostname("mybox")
func Hostname(name string) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t\n\r/") {
		slog.Warn("Ignoring invalid hostname declaration", "hostname", name)
		return
	}
	wantedHostname = name
}

type hostnameManager struct{}

func (h hostnameManager) ResourceName() ResourceName { return ResourceHostname }
func (h hostnameManager) Wanted() []string {
	if wantedHostname == "" {
		return nil
	}
	return []string{wantedHostname}
}
func (h hostnameManager) Match(want, have string) bool { return want == strings.TrimSpace(have) }

// current reads the persistent hostname.
func (h hostnameManager) current() (string, error) {
	content, err := sudoRead(hostnamePath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(content)), nil
}

// ListInstalled reports the current hostname only when it already matches a
// declaration, so a differing hostname reads as "to install" and never as an
// uninstall candidate.
func (h hostnameManager) ListInstalled() ([]string, error) {
	current, err := h.current()
	if err != nil {
		return nil, err
	}
	if current != "" && slices.Contains(h.Wanted(), current) {
		return []string{current}, nil
	}
	return []string{}, nil
}

func (h hostnameManager) Install(names []string) error {
	for _, name := range names {
		slog.Info("Setting hostname", "hostname", name)
		if err := setHostname(name); err != nil {
			return err
		}
	}
	return nil
}

func (h hostnameManager) Uninstall(names []string) error {
	// The system always has some hostname; there is nothing to uninstall.
	slog.Warn("Skipping uninstall for hostname", "count", len(names))
	return nil
}

// SaveAsGo captures the current hostname unless it is already declared.
func (h hostnameManager) SaveAsGo(wanted []string) error {
	current, err := h.current()
	if err != nil {
		return err
	}
	if current == "" || current == "localhost" {
		logSuccess(string(ResourceHostname))
		return nil
	}
	return writeSaved(ResourceHostname, "hostname.go", "Hostname", subtract(h, []string{current}, wanted))
}
