package fest

import (
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/emad-elsaid/types"
)

// sysctlConfPath is the single file fest owns for kernel parameter declarations.
var sysctlConfPath = "/etc/sysctl.d/99-fest.conf"

var wantedSysctl []string

// applySysctlPair sets one live kernel parameter; tests stub it.
var applySysctlPair = func(key, value string) error {
	return types.Sudo("sysctl", "-w", key+"="+value).Interactive().Error()
}

// Sysctl declares kernel parameters as key=value pairs.
// Pairs are persisted in /etc/sysctl.d/99-fest.conf and applied live.
//
// Example:
//
//	fest.Sysctl(
//	    "kernel.dmesg_restrict=1",
//	    "fs.inotify.max_user_watches=1048576",
//	)
func Sysctl(pairs ...string) {
	for _, pair := range pairs {
		if strings.ContainsAny(pair, "\n\r") {
			slog.Warn("Ignoring invalid sysctl declaration", "declaration", pair)
			continue
		}
		if key, value := parseSysctlPair(pair); key == "" || value == "" {
			slog.Warn("Ignoring invalid sysctl declaration", "declaration", pair)
			continue
		}
		addUnique(&wantedSysctl, pair)
	}
}

type sysctlManager struct{}

func (s sysctlManager) ResourceName() ResourceName { return ResourceSysctl }
func (s sysctlManager) Wanted() []string           { return slices.Clone(wantedSysctl) }
func (s sysctlManager) Match(want, have string) bool {
	return normalizeSysctl(want) == normalizeSysctl(have)
}

func (s sysctlManager) ListInstalled() ([]string, error) {
	content, err := sudoRead(sysctlConfPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	return parseSysctlFile(string(content)), nil
}

// sync converges the managed file to the declared pairs and applies them
// live. Live values are applied first: a failed apply must leave the file
// unchanged so the next diff retries instead of silently accepting defeat.
func (s sysctlManager) sync() error {
	pairs := s.Wanted()

	if len(pairs) == 0 {
		// No declarations at all: the managed file stops reasserting anything.
		slog.Info("Removing managed sysctl file; live values persist until reboot", "path", sysctlConfPath)
		return types.Sudo("rm", "-f", sysctlConfPath).Interactive().Error()
	}

	for _, pair := range pairs {
		key, value := parseSysctlPair(pair)
		slog.Info("Applying sysctl", "key", key, "value", value)
		if err := applySysctlPair(key, value); err != nil {
			return err
		}
	}

	content, err := sysctlContent(pairs)
	if err != nil {
		return err
	}
	return deployText(content, sysctlConfPath, 0644)
}

func (s sysctlManager) Install(pairs []string) error {
	return s.sync()
}

func (s sysctlManager) Uninstall(pairs []string) error {
	// Dropped pairs stay live until reboot; the file no longer reasserts them.
	slog.Info("Removing sysctl declarations; live values persist until reboot", "count", len(pairs))
	return s.sync()
}

// UninstallPreview describes what happens to each pair that is no longer declared.
func (s sysctlManager) UninstallPreview(pairs []string) map[string]string {
	wantedKeys := make(map[string]bool)
	for _, want := range s.Wanted() {
		if key, _ := parseSysctlPair(want); key != "" {
			wantedKeys[key] = true
		}
	}

	preview := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		key, _ := parseSysctlPair(pair)
		if wantedKeys[key] {
			preview[pair] = "superseded by a new declared value"
		} else {
			preview[pair] = "remove from 99-fest.conf"
		}
	}
	return preview
}

func (s sysctlManager) SaveAsGo(wanted []string) error {
	return saveAsGo(s, wanted, nil, "sysctl.go", "Sysctl", nil)
}

// parseSysctlPair splits a key=value declaration, trimming whitespace around both parts.
func parseSysctlPair(pair string) (key, value string) {
	key, value, ok := strings.Cut(pair, "=")
	if !ok {
		return "", ""
	}
	return strings.TrimSpace(key), strings.TrimSpace(value)
}

// normalizeSysctl renders a pair in canonical key=value form; malformed input is kept verbatim so it never matches.
func normalizeSysctl(pair string) string {
	key, value := parseSysctlPair(pair)
	if key == "" || value == "" {
		return pair
	}
	return key + "=" + value
}

// parseSysctlFile extracts the key=value pairs a sysctl.d file declares.
func parseSysctlFile(content string) []string {
	var pairs []string
	for line := range strings.SplitSeq(content, "\n") {
		if comment, _, ok := strings.Cut(line, "#"); ok {
			line = comment
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value := parseSysctlPair(line)
		if key == "" || value == "" {
			continue
		}
		pairs = append(pairs, key+"="+value)
	}
	return pairs
}

// sysctlContent renders the managed sysctl file for the given pairs.
func sysctlContent(pairs []string) (string, error) {
	var b strings.Builder
	b.WriteString("# Managed by fest; manual edits are overwritten.\n")
	for _, pair := range pairs {
		key, value := parseSysctlPair(pair)
		if key == "" || value == "" {
			return "", fmt.Errorf("invalid sysctl declaration: %q", pair)
		}
		fmt.Fprintf(&b, "%s = %s\n", key, value)
	}
	return b.String(), nil
}
