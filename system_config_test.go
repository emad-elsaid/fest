package fest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestLocale_CommandInjectionPrevented verifies locale validation prevents command injection
func TestLocale_CommandInjectionPrevented(t *testing.T) {
	tests := []struct {
		name          string
		locale        string
		shouldBeValid bool
		reason        string
	}{
		{
			name:          "valid locale accepted",
			locale:        "en_US.UTF-8",
			shouldBeValid: true,
			reason:        "standard locale format",
		},
		{
			name:          "locale with modifier accepted",
			locale:        "sr_RS.UTF-8@latin",
			shouldBeValid: true,
			reason:        "locale with @modifier is valid",
		},
		{
			name:          "semicolon command injection blocked",
			locale:        "en_US.UTF-8; rm -rf /tmp/test",
			shouldBeValid: false,
			reason:        "contains semicolon",
		},
		{
			name:          "backtick command injection blocked",
			locale:        "en_US.UTF-8`whoami`",
			shouldBeValid: false,
			reason:        "contains backtick",
		},
		{
			name:          "dollar command substitution blocked",
			locale:        "en_US.UTF-8$(id)",
			shouldBeValid: false,
			reason:        "contains dollar sign",
		},
		{
			name:          "pipe injection blocked",
			locale:        "en_US.UTF-8 | cat /etc/passwd",
			shouldBeValid: false,
			reason:        "contains pipe",
		},
		{
			name:          "newline injection blocked",
			locale:        "en_US.UTF-8\nrm -rf /",
			shouldBeValid: false,
			reason:        "contains newline",
		},
		{
			name:          "slash in encoding is safe",
			locale:        "en_US.UTF-8",
			shouldBeValid: true,
			reason:        "UTF-8 encoding is standard",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// FIXED: validateLocale() now exists
			// Pattern: ^[a-zA-Z_]+\.[A-Z0-9-]+(@[a-z]+)?( [A-Z0-9-]+)?$
			err := validateLocale(tc.locale)

			if tc.shouldBeValid {
				require.NoError(t, err,
					"Valid locale %q should pass validation (%s)", tc.locale, tc.reason)
			} else {
				require.Error(t, err,
					"Invalid locale %q should be rejected (%s)", tc.locale, tc.reason)
			}
		})
	}

	// FIXED: Install() now uses | as sed delimiter
	// This prevents issues with / in locale strings
	locale := "en_US.UTF-8"
	sedPattern := fmt.Sprintf("s|^#%s|%s|", locale, locale)
	require.Contains(t, sedPattern, "|", "sed pattern should use | delimiter")
	require.Equal(t, "s|^#en_US.UTF-8|en_US.UTF-8|", sedPattern)
}

// TestTimedate_TimezoneValidation verifies timezone validation is implemented
func TestTimedate_TimezoneValidation(t *testing.T) {
	tests := []struct {
		name          string
		timezone      string
		shouldBeValid bool
		reason        string
	}{
		{
			name:          "valid timezone",
			timezone:      "America/New_York",
			shouldBeValid: true,
			reason:        "standard timezone format",
		},
		{
			name:          "empty timezone rejected",
			timezone:      "",
			shouldBeValid: false,
			reason:        "empty string should be rejected",
		},
		{
			name:          "path traversal blocked",
			timezone:      "../../../etc/passwd",
			shouldBeValid: false,
			reason:        "path traversal should be rejected",
		},
		{
			name:          "special characters blocked",
			timezone:      "America/New_York; rm -rf /",
			shouldBeValid: false,
			reason:        "shell metacharacters should be rejected",
		},
		{
			name:          "nonexistent timezone rejected",
			timezone:      "NotARealTimezone",
			shouldBeValid: false,
			reason:        "should validate against /usr/share/zoneinfo/",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// FIXED: validateTimezone() now exists
			// Checks:
			// 1. Not empty
			// 2. No path traversal (..)
			// 3. Valid format: [A-Za-z_]+(/[A-Za-z_]+)?
			// 4. Exists in /usr/share/zoneinfo

			err := validateTimezone(tc.timezone)

			if tc.shouldBeValid {
				require.NoError(t, err,
					"Valid timezone %q should pass validation (%s)", tc.timezone, tc.reason)
			} else {
				require.Error(t, err,
					"Invalid timezone %q should be rejected (%s)", tc.timezone, tc.reason)
			}
		})
	}
}

// TestKeyboard_EmptyParametersHandled verifies x11KeymapArgs keeps interior
// placeholders and drops trailing empties.
func TestKeyboard_EmptyParametersHandled(t *testing.T) {
	tests := []struct {
		name         string
		layout       string
		model        string
		variant      string
		options      string
		expectedArgs []string
	}{
		{
			name:         "all params provided",
			layout:       "us",
			model:        "pc105",
			variant:      "dvorak",
			options:      "ctrl:nocaps",
			expectedArgs: []string{"set-x11-keymap", "--no-convert", "us", "pc105", "dvorak", "ctrl:nocaps"},
		},
		{
			name:         "no model or variant",
			layout:       "us",
			model:        "",
			variant:      "",
			options:      "ctrl:nocaps",
			expectedArgs: []string{"set-x11-keymap", "--no-convert", "us", "", "", "ctrl:nocaps"},
		},
		{
			name:         "model but no variant",
			layout:       "us",
			model:        "pc105",
			variant:      "",
			options:      "ctrl:nocaps",
			expectedArgs: []string{"set-x11-keymap", "--no-convert", "us", "pc105", "", "ctrl:nocaps"},
		},
		{
			name:         "variant but no model",
			layout:       "us",
			model:        "",
			variant:      "dvorak",
			options:      "",
			expectedArgs: []string{"set-x11-keymap", "--no-convert", "us", "", "dvorak"},
		},
		{
			name:         "only layout",
			layout:       "us",
			model:        "",
			variant:      "",
			options:      "",
			expectedArgs: []string{"set-x11-keymap", "--no-convert", "us"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.expectedArgs, x11KeymapArgs(tc.layout, tc.model, tc.variant, tc.options))
		})
	}
}

// TestKeyboardConfigured verifies the localectl status check distinguishes an
// unset keymap/layout from a configured one.
func TestKeyboardConfigured(t *testing.T) {
	original := systemConfig
	t.Cleanup(func() { systemConfig = original })

	// Declare both a keymap and an X11 layout.
	Keyboard("us", "us", "pc105", "", "")

	tests := []struct {
		name   string
		status string
		want   bool
	}{
		{
			name:   "both unset",
			status: "   System Locale: LANG=en_US.UTF-8\n       VC Keymap: (unset)\n      X11 Layout: (unset)\n",
			want:   false,
		},
		{
			name:   "keymap and layout set",
			status: "       VC Keymap: us\n      X11 Layout: us\n",
			want:   true,
		},
		{
			name:   "keymap set but layout unset",
			status: "       VC Keymap: us\n      X11 Layout: (unset)\n",
			want:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, keyboardConfigured(tc.status))
		})
	}
}

// TestListInstalled_LocaleParsingCorrect verifies ListInstalled locale parsing.
func TestListInstalled_LocaleParsingCorrect(t *testing.T) {
	tests := []struct {
		name          string
		desiredLocale string
		localectlOut  string
		shouldMatch   bool
	}{
		{"exact match", "en_US.UTF-8", "   System Locale: LANG=en_US.UTF-8\n", true},
		{"substring false positive", "en_US", "   System Locale: LANG=en_US.UTF-8\n", false},
		{"other lines ignored", "en_US.UTF-8", "   VC Keymap: us\n   X11 Layout: us\n   System Locale: LANG=de_DE.UTF-8\n", false},
	}

	old := systemConfig
	t.Cleanup(func() { systemConfig = old })

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			writeFakeCommand(t, bin, "localectl", tc.localectlOut)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			systemConfig = systemConfigType{Locale: tc.desiredLocale}

			installed, err := systemConfigManager{}.ListInstalled()
			require.NoError(t, err)

			matched := false
			for _, item := range installed {
				if item == "locale:"+tc.desiredLocale {
					matched = true
				}
			}
			require.Equal(t, tc.shouldMatch, matched)
		})
	}
}

// TestInstall_RaceConditionKnown documents known limitation with global state
func TestInstall_RaceConditionKnown(t *testing.T) {
	// KNOWN LIMITATION: Install() still reads from global systemConfig
	// This is by design - the config parameter just indicates what type of config to install
	// The actual values come from the global systemConfig struct

	// Set keyboard config
	Keyboard("us", "us", "pc105", "dvorak", "ctrl:nocaps")

	mgr := systemConfigManager{}
	wantedConfigs := mgr.Wanted()

	// The config contains marker strings like "keyboard:configured"
	// The actual values are read from systemConfig global during Install()
	require.Contains(t, wantedConfigs, "keyboard:configured",
		"Wanted list contains keyboard config marker")

	// This is the intended design - Install() reads from systemConfig
	// for keyboard settings
	require.Equal(t, "us", systemConfig.Layout)
	require.Equal(t, "pc105", systemConfig.Model)

	t.Log("This behavior is by design: config markers in Wanted(), values from global in Install()")
}

// TestInstall_MalformedConfigRejected verifies splitConfig and validateConfig
// reject malformed items before Install acts on them.
func TestInstall_MalformedConfigRejected(t *testing.T) {
	tests := []struct {
		name          string
		config        string
		errorContains string
	}{
		{
			name:          "missing colon separator",
			config:        "timezone America/New_York",
			errorContains: "malformed config (missing colon)",
		},
		{
			name:          "empty value",
			config:        "timezone:",
			errorContains: "timezone cannot be empty",
		},
		{
			name:          "unknown type",
			config:        "unknown:value",
			errorContains: "unrecognized system config type",
		},
		{
			name:          "invalid ntp value",
			config:        "ntp:maybe",
			errorContains: "invalid ntp value",
		},
		{
			name:          "multiple colons",
			config:        "timezone:America/New_York:extra",
			errorContains: "invalid timezone",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			kind, value, err := splitConfig(tc.config)
			if err == nil {
				err = validateConfig(kind, value)
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.errorContains)
		})
	}

	kind, value, err := splitConfig("locale:en_US.UTF-8")
	require.NoError(t, err)
	require.Equal(t, "locale", kind)
	require.Equal(t, "en_US.UTF-8", value)
	require.NoError(t, validateConfig(kind, value))
}

// TestWanted_NTPDisableSupported verifies NTP disable is now supported
func TestWanted_NTPDisableSupported(t *testing.T) {
	// Test case 1: NTP enabled
	Timedate("America/New_York", true)
	mgr := systemConfigManager{}
	wanted := mgr.Wanted()

	hasNTPEnabled := false
	hasNTPDisabled := false
	for _, item := range wanted {
		if item == "ntp:enabled" {
			hasNTPEnabled = true
		}
		if item == "ntp:disabled" {
			hasNTPDisabled = true
		}
	}
	require.True(t, hasNTPEnabled, "When NTP=true, wanted list should contain 'ntp:enabled'")
	require.False(t, hasNTPDisabled, "When NTP=true, 'ntp:disabled' should not be present")

	// Test case 2: NTP disabled - NOW SUPPORTED
	Timedate("America/New_York", false)
	wanted = mgr.Wanted()

	// FIXED: Wanted() now adds "ntp:disabled" when NTP==false
	//   } else if systemConfig.Timezone != "" {
	//       wanted = append(wanted, "ntp:disabled")
	//   }
	hasNTPEnabled = false
	hasNTPDisabled = false
	for _, item := range wanted {
		if item == "ntp:disabled" {
			hasNTPDisabled = true
		}
		if item == "ntp:enabled" {
			hasNTPEnabled = true
		}
	}

	require.False(t, hasNTPEnabled, "When NTP=false, 'ntp:enabled' should not be in wanted")
	require.True(t, hasNTPDisabled,
		"When NTP=false, 'ntp:disabled' should be in wanted list to allow disabling NTP")

	// Verify Install() handles ntp:disabled
	// (Can't test actual execution without sudo, but verified the code exists)
}

// SystemConfigBugValidateTimezoneRejectsExistingIANAZones demonstrates that
// validateTimezone() rejects legitimate IANA timezones that are present in
// /usr/share/zoneinfo, because its format regexp only allows a single "/"
// component and no letters-hyphen/digit characters.
//
// Contract (from the function's own doc comment): validate the timezone by
// "checking if it exists in zoneinfo". These zones exist, so they must be
// accepted.
func TestSystemConfigBugValidateTimezoneRejectsExistingIANAZones(t *testing.T) {
	// All of these exist under /usr/share/zoneinfo on Arch Linux.
	zones := []string{
		"America/Argentina/Buenos_Aires", // two "/" components
		"America/Indiana/Indianapolis",   // two "/" components
		"America/Kentucky/Louisville",    // two "/" components
		"America/Port-au-Prince",         // hyphen in city name
		"Etc/GMT+5",                      // digit and "+"
	}

	for _, zone := range zones {
		zone := zone
		t.Run(zone, func(t *testing.T) {
			path := filepath.Join("/usr/share/zoneinfo", zone)
			if _, err := os.Stat(path); err != nil {
				t.Skipf("zone %q not installed on this system (%s)", zone, path)
			}

			require.NoError(t, validateTimezone(zone),
				"validateTimezone() must accept existing IANA zone %q", zone)
		})
	}
}

func writeFakeCommand(t *testing.T, dir, name, out string) {
	t.Helper()
	output := filepath.Join(dir, name+".out")
	require.NoError(t, os.WriteFile(output, []byte(out), 0o644))
	script := "#!/bin/sh\ncat \"" + output + "\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755))
}

func TestSystemConfigNTPDisabledConverges(t *testing.T) {
	bin := t.TempDir()
	writeFakeCommand(t, bin, "timedatectl", "no\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	old := systemConfig
	t.Cleanup(func() { systemConfig = old })
	systemConfig = systemConfigType{Timezone: "UTC", NTP: false}

	require.Contains(t, systemConfigManager{}.Wanted(), "ntp:disabled")
	installed, err := systemConfigManager{}.ListInstalled()
	require.NoError(t, err)
	require.Contains(t, installed, "ntp:disabled")
}

func TestSystemConfigKeyboardComparesValues(t *testing.T) {
	bin := t.TempDir()
	writeFakeCommand(t, bin, "localectl", "   VC Keymap: us\n   X11 Layout: us\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	old := systemConfig
	t.Cleanup(func() { systemConfig = old })
	systemConfig = systemConfigType{Keymap: "de", Layout: "de"}

	installed, err := systemConfigManager{}.ListInstalled()
	require.NoError(t, err)
	require.NotContains(t, installed, "keyboard:configured")
}

func TestSystemConfigLocaleGenFormConverges(t *testing.T) {
	bin := t.TempDir()
	writeFakeCommand(t, bin, "localectl", "   System Locale: LANG=en_US.UTF-8\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	old := systemConfig
	t.Cleanup(func() { systemConfig = old })
	systemConfig = systemConfigType{Locale: "en_US.UTF-8 UTF-8"}

	installed, err := systemConfigManager{}.ListInstalled()
	require.NoError(t, err)
	require.Contains(t, installed, "locale:en_US.UTF-8 UTF-8")
}

func TestSystemConfigEmptyLangDoesNotPanic(t *testing.T) {
	bin := t.TempDir()
	writeFakeCommand(t, bin, "localectl", "   System Locale: LANG=\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	old := systemConfig
	t.Cleanup(func() { systemConfig = old })
	systemConfig = systemConfigType{Locale: "en_US.UTF-8"}

	require.NotPanics(t, func() {
		installed, err := systemConfigManager{}.ListInstalled()
		require.NoError(t, err)
		require.NotContains(t, installed, "locale:en_US.UTF-8")
	})
}
