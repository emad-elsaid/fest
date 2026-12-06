package fest

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/emad-elsaid/types"
)

// systemConfigType holds system configuration settings
type systemConfigType struct {
	// Timedate
	Timezone string
	NTP      bool

	// Locale
	Locale string

	// Keyboard
	Keymap  string
	Layout  string
	Model   string
	Variant string
	Options string
}

var systemConfig = systemConfigType{}

// validateLocale ensures locale string is safe for shell commands
func validateLocale(locale string) error {
	if locale == "" {
		return fmt.Errorf("locale cannot be empty")
	}
	// Locale format: language_TERRITORY.ENCODING [MODIFIER]
	// Example: en_US.UTF-8, en_US.UTF-8 UTF-8, sr_RS.UTF-8@latin
	pattern := regexp.MustCompile(`^[a-zA-Z_]+\.[A-Z0-9-]+(@[a-z]+)?( [A-Z0-9-]+)?$`)
	if !pattern.MatchString(locale) {
		return fmt.Errorf("invalid locale format: %s", locale)
	}
	return nil
}

// firstWord returns the first whitespace-separated word.
func firstWord(s string) string {
	if fields := strings.Fields(s); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

// validateTimezone ensures timezone is valid by checking if it exists
func validateTimezone(timezone string) error {
	if timezone == "" {
		return fmt.Errorf("timezone cannot be empty")
	}
	// Check for path traversal attempts
	if strings.Contains(timezone, "..") {
		return fmt.Errorf("invalid timezone (path traversal): %s", timezone)
	}
	// Validate format: IANA zones are one or more "/"-separated components that
	// may contain letters, digits, "_", "-" and "+" (e.g. America/New_York,
	// America/Argentina/Buenos_Aires, America/Port-au-Prince, Etc/GMT+5).
	pattern := regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$`)
	if !pattern.MatchString(timezone) {
		return fmt.Errorf("invalid timezone format: %s", timezone)
	}
	// Verify it exists in zoneinfo
	zonePath := filepath.Join("/usr/share/zoneinfo", timezone)
	if _, err := os.Stat(zonePath); os.IsNotExist(err) {
		return fmt.Errorf("timezone not found: %s", timezone)
	}
	return nil
}

// Timedate sets timezone and NTP configuration.
// This configures the system timezone and enables/disables NTP time synchronization.
//
// Example:
//
//	fest.Timedate("America/New_York", true)  // Set timezone and enable NTP
func Timedate(timezone string, ntp bool) {
	systemConfig.Timezone = timezone
	systemConfig.NTP = ntp
}

// Locale sets the system locale.
// The locale string should match an entry in /etc/locale.gen.
//
// Example:
//
//	fest.Locale("en_US.UTF-8 UTF-8")
func Locale(locale string) {
	systemConfig.Locale = locale
}

// Keyboard sets keyboard configuration for both console and X11.
// Parameters:
//   - keymap: Console keymap (e.g., "us")
//   - layout: X11 keyboard layout (e.g., "us,ara" for multiple layouts)
//   - model: Keyboard model (e.g., "pc105")
//   - variant: Layout variant (e.g., "dvorak")
//   - options: Keyboard options (e.g., "ctrl:nocaps,grp:alt_shift_toggle")
//
// Example:
//
//	fest.Keyboard("us", "us", "pc105", "", "ctrl:nocaps")
func Keyboard(keymap, layout, model, variant, options string) {
	systemConfig.Keymap = keymap
	systemConfig.Layout = layout
	systemConfig.Model = model
	systemConfig.Variant = variant
	systemConfig.Options = options
}

type systemConfigManager struct{}

func (s systemConfigManager) ResourceName() ResourceName { return ResourceSystemConfig }
func (s systemConfigManager) Wanted() []string {
	var wanted []string
	if systemConfig.Timezone != "" {
		wanted = append(wanted, "timezone:"+systemConfig.Timezone)
	}
	if systemConfig.NTP {
		wanted = append(wanted, "ntp:enabled")
	} else if systemConfig.Timezone != "" {
		// Support disabling NTP when timezone is set
		wanted = append(wanted, "ntp:disabled")
	}
	if systemConfig.Locale != "" {
		wanted = append(wanted, "locale:"+systemConfig.Locale)
	}
	if systemConfig.Keymap != "" || systemConfig.Layout != "" {
		wanted = append(wanted, "keyboard:configured")
	}
	return wanted
}
func (s systemConfigManager) Match(want, have string) bool { return want == have }
func (s systemConfigManager) ListInstalled() ([]string, error) {
	var installed []string

	// Check timezone
	if systemConfig.Timezone != "" {
		output, err := types.Cmd("timedatectl", "show", "-p", "Timezone", "--value").StdoutErr()
		if err == nil && strings.TrimSpace(output) == systemConfig.Timezone {
			installed = append(installed, "timezone:"+systemConfig.Timezone)
		}
	}

	// Check NTP
	if systemConfig.NTP || systemConfig.Timezone != "" {
		want, state := "no", "ntp:disabled"
		if systemConfig.NTP {
			want, state = "yes", "ntp:enabled"
		}
		output, err := types.Cmd("timedatectl", "show", "-p", "NTP", "--value").StdoutErr()
		if err == nil && strings.TrimSpace(output) == want {
			installed = append(installed, state)
		}
	}

	// Check locale and keyboard from one localectl call.
	var localectl string
	if systemConfig.Locale != "" || systemConfig.Keymap != "" || systemConfig.Layout != "" {
		localectl, _ = types.Cmd("localectl", "status").StdoutErr()
	}

	if systemConfig.Locale != "" {
		wantLocale := firstWord(systemConfig.Locale)
		for _, line := range strings.Split(localectl, "\n") {
			line = strings.TrimSpace(line)
			if strings.Contains(line, "LANG=") {
				if idx := strings.Index(line, "LANG="); idx != -1 {
					langPart := line[idx+5:]
					fields := strings.FieldsFunc(langPart, func(r rune) bool {
						return r == ' ' || r == '\t' || r == ','
					})
					if len(fields) > 0 && fields[0] == wantLocale {
						installed = append(installed, "locale:"+systemConfig.Locale)
						break
					}
				}
			}
		}
	}

	// Check keyboard. localectl prints "VC Keymap: (unset)" and
	// "X11 Layout: (unset)" when nothing is configured, so the mere presence of
	// the labels must not count as configured.
	if systemConfig.Keymap != "" || systemConfig.Layout != "" {
		if keyboardConfigured(localectl) {
			installed = append(installed, "keyboard:configured")
		}
	}

	return installed, nil
}

// keyboardConfigured reports whether localectl's status output already shows
// the declared keyboard settings. localectl always prints the VC Keymap and
// X11 Layout labels, using "(unset)" when nothing is configured, so the labels
// alone are not evidence that the keyboard is set up.
func keyboardConfigured(status string) bool {
	keymap, layout := "", ""
	for _, line := range strings.Split(status, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "VC Keymap:"); ok {
			keymap = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "X11 Layout:"); ok {
			layout = strings.TrimSpace(v)
		}
	}

	isSet := func(v string) bool { return v != "" && v != "(unset)" }
	return (systemConfig.Keymap == "" || (isSet(keymap) && keymap == systemConfig.Keymap)) &&
		(systemConfig.Layout == "" || (isSet(layout) && layout == systemConfig.Layout))
}

// x11KeymapArgs builds localectl set-x11-keymap arguments. Empty interior
// values stay as placeholders; trailing empties are dropped. --no-convert
// stops localectl deriving a console keymap from the X11 layout.
func x11KeymapArgs(layout, model, variant, options string) []string {
	args := []string{"set-x11-keymap", "--no-convert", layout}
	optional := []string{model, variant, options}
	for len(optional) > 0 && optional[len(optional)-1] == "" {
		optional = optional[:len(optional)-1]
	}
	return append(args, optional...)
}

// splitConfig splits a "kind:value" system config item.
func splitConfig(cfg string) (kind, value string, err error) {
	kind, value, ok := strings.Cut(cfg, ":")
	if !ok {
		return "", "", fmt.Errorf("malformed config (missing colon): %s", cfg)
	}
	return kind, value, nil
}

// validateConfig checks a parsed system config item before Install acts on it.
func validateConfig(kind, value string) error {
	switch kind {
	case "timezone":
		if err := validateTimezone(value); err != nil {
			return fmt.Errorf("invalid timezone: %w", err)
		}
	case "ntp":
		if value != "enabled" && value != "disabled" {
			return fmt.Errorf("invalid ntp value (must be enabled or disabled): %s", value)
		}
	case "locale":
		if err := validateLocale(value); err != nil {
			return fmt.Errorf("invalid locale: %w", err)
		}
	case "keyboard":
		// Keyboard values come from the Keyboard() globals, not this string.
	default:
		return fmt.Errorf("unrecognized system config type: %s", kind)
	}
	return nil
}

func (s systemConfigManager) Install(configs []string) error {
	for _, cfg := range configs {
		kind, value, err := splitConfig(cfg)
		if err != nil {
			return err
		}
		if err := validateConfig(kind, value); err != nil {
			return err
		}

		switch kind {
		case "timezone":
			slog.Info("Setting timezone", "timezone", value)
			if err := types.Sudo("timedatectl", "set-timezone", value).Interactive().Error(); err != nil {
				return err
			}
		case "ntp":
			if value == "enabled" {
				slog.Info("Enabling NTP")
				if err := types.Sudo("timedatectl", "set-ntp", "true").Interactive().Error(); err != nil {
					return err
				}
			} else {
				slog.Info("Disabling NTP")
				if err := types.Sudo("timedatectl", "set-ntp", "false").Interactive().Error(); err != nil {
					return err
				}
			}
		case "locale":
			slog.Info("Setting locale", "locale", value)
			// Use | as sed delimiter to avoid issues with / in locale strings
			sedPattern := fmt.Sprintf("s|^#%s|%s|", value, value)
			if err := types.Sudo("sed", "-i", sedPattern, "/etc/locale.gen").Interactive().Error(); err != nil {
				slog.Warn("Failed to uncomment locale in /etc/locale.gen", "error", err)
			}
			if err := types.Sudo("locale-gen").Interactive().Error(); err != nil {
				return err
			}
			if err := types.Sudo("localectl", "set-locale", "LANG="+firstWord(value)).Interactive().Error(); err != nil {
				return err
			}
		case "keyboard":
			slog.Info("Setting keyboard configuration")
			keymap := systemConfig.Keymap
			if keymap == "" {
				keymap = "us"
			}
			if err := types.Sudo("localectl", "set-keymap", keymap).Interactive().Error(); err != nil {
				return err
			}

			if systemConfig.Layout != "" {
				args := x11KeymapArgs(systemConfig.Layout, systemConfig.Model, systemConfig.Variant, systemConfig.Options)
				if err := types.Sudo("localectl", args...).Interactive().Error(); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("unrecognized system config type: %s", kind)
		}
	}
	return nil
}

func (s systemConfigManager) Uninstall(configs []string) error {
	slog.Warn("Skipping uninstall for system config", "count", len(configs))
	return nil
}

// localectlStatus holds the settings parsed from localectl status output.
type localectlStatus struct {
	locale, keymap, layout, model, variant, options string
}

// parseLocalectl extracts the live settings localectl reports, with "(unset)" values cleared.
func parseLocalectl(status string) localectlStatus {
	var s localectlStatus
	for line := range strings.SplitSeq(status, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "System Locale:"); ok {
			s.locale = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "VC Keymap:"); ok {
			s.keymap = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "X11 Layout:"); ok {
			s.layout = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "X11 Model:"); ok {
			s.model = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "X11 Variant:"); ok {
			s.variant = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "X11 Options:"); ok {
			s.options = strings.TrimSpace(v)
		}
	}

	for _, field := range []*string{&s.keymap, &s.layout, &s.model, &s.variant, &s.options} {
		if *field == "(unset)" {
			*field = ""
		}
	}
	return s
}

// liveSystemConfig is the system configuration currently in effect.
type liveSystemConfig struct {
	timezone string
	ntp      bool
	ntpKnown bool
	locale   localectlStatus
}

// readLiveSystemConfig reads the timezone, NTP state and localectl settings.
func readLiveSystemConfig() liveSystemConfig {
	var live liveSystemConfig

	if out, err := types.Cmd("timedatectl", "show", "-p", "Timezone", "--value").StdoutErr(); err == nil {
		live.timezone = strings.TrimSpace(out)
	}
	if out, err := types.Cmd("timedatectl", "show", "-p", "NTP", "--value").StdoutErr(); err == nil {
		live.ntp = strings.TrimSpace(out) == "yes"
		live.ntpKnown = true
	}
	if out, err := types.Cmd("localectl", "status").StdoutErr(); err == nil {
		live.locale = parseLocalectl(out)
	}

	return live
}

// localeGenForm converts a LANG value like en_US.UTF-8 (or sr_RS.UTF-8@latin)
// into the locale.gen form fest.Locale expects.
func localeGenForm(lang string) string {
	base, _, _ := strings.Cut(lang, "@")
	dot := strings.LastIndex(base, ".")
	if dot == -1 || dot == len(base)-1 {
		return ""
	}
	return lang + " " + base[dot+1:]
}

// SaveAsGo captures the live system configuration the user has not already declared.
func (s systemConfigManager) SaveAsGo(wanted []string) error {
	src, captured := systemConfigSaveSource(readLiveSystemConfig())
	if !captured {
		logSuccess(string(ResourceSystemConfig))
		return nil
	}
	if err := os.WriteFile("save_system_config.go", []byte(src), 0644); err != nil {
		return err
	}
	logSuccess(string(ResourceSystemConfig), "file", "save_system_config.go")
	return nil
}

// systemConfigSaveSource renders the capture file; it reports whether anything was captured.
func systemConfigSaveSource(live liveSystemConfig) (string, bool) {
	var b strings.Builder
	b.WriteString("package main\n\nimport \"github.com/emad-elsaid/fest\"\n\nfunc init() {\n")

	captured := false
	// An unknown NTP state must not be captured as "disabled": Timedate
	// requires a value, so the timezone is skipped when NTP cannot be read.
	if systemConfig.Timezone == "" && live.ntpKnown && live.timezone != "" && live.timezone != "n/a" {
		fmt.Fprintf(&b, "\tfest.Timedate(%q, %v)\n", live.timezone, live.ntp)
		captured = true
	}

	if systemConfig.Locale == "" {
		// localectl may print several variables; LANG is the one fest.Locale drives.
		lang := ""
		for _, field := range strings.Fields(live.locale.locale) {
			if l, ok := strings.CutPrefix(field, "LANG="); ok {
				lang = l
				break
			}
		}
		if gen := localeGenForm(lang); gen != "" {
			fmt.Fprintf(&b, "\tfest.Locale(%q)\n", gen)
			captured = true
		}
	}

	if systemConfig.Keymap == "" && systemConfig.Layout == "" && (live.locale.keymap != "" || live.locale.layout != "") {
		fmt.Fprintf(&b, "\tfest.Keyboard(%q, %q, %q, %q, %q)\n",
			live.locale.keymap, live.locale.layout, live.locale.model, live.locale.variant, live.locale.options)
		captured = true
	}

	b.WriteString("}\n")
	return b.String(), captured
}
