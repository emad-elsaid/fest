package fest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// go test binaries carry no published version, so Version falls back.
func TestVersion(t *testing.T) {
	require.Equal(t, "(devel)", Version())
}

func TestIsPublishedVersion(t *testing.T) {
	require.True(t, isPublishedVersion("v0.12.0"))
	require.False(t, isPublishedVersion(""))
	require.False(t, isPublishedVersion("(devel)"))
	require.False(t, isPublishedVersion("v0.0.0-00010101000000-000000000000"),
		"local replace directives report a zero pseudo-version, not a release")
}

func TestLocaleGenForm(t *testing.T) {
	require.Equal(t, "en_US.UTF-8 UTF-8", localeGenForm("en_US.UTF-8"))
	require.Equal(t, "C.UTF-8 UTF-8", localeGenForm("C.UTF-8"))
	require.Equal(t, "sr_RS.UTF-8@latin UTF-8", localeGenForm("sr_RS.UTF-8@latin"),
		"the modifier is part of the locale, never the encoding")
	require.Empty(t, localeGenForm("C"))
	require.Empty(t, localeGenForm("weird."))
}

func TestParseLocalectl(t *testing.T) {
	status := `   System Locale: LANG=en_US.UTF-8
       VC Keymap: us
      X11 Layout: us,ara
       X11 Model: pc105
     X11 Variant: (unset)
     X11 Options: ctrl:nocaps
`
	got := parseLocalectl(status)
	require.Equal(t, "LANG=en_US.UTF-8", got.locale)
	require.Equal(t, "us", got.keymap)
	require.Equal(t, "us,ara", got.layout)
	require.Equal(t, "pc105", got.model)
	require.Empty(t, got.variant, "(unset) must be cleared")
	require.Equal(t, "ctrl:nocaps", got.options)

	empty := parseLocalectl(`   VC Keymap: (unset)
      X11 Layout: (unset)
`)
	require.Empty(t, empty.keymap)
	require.Empty(t, empty.layout)
}

// withEmptySystemConfig empties the declarations for the duration of a test.
func withEmptySystemConfig(t *testing.T) {
	t.Helper()
	original := systemConfig
	systemConfig = systemConfigType{}
	t.Cleanup(func() { systemConfig = original })
}

func TestSystemConfigSaveSource(t *testing.T) {
	live := liveSystemConfig{
		timezone: "America/New_York",
		ntp:      true,
		ntpKnown: true,
		locale: localectlStatus{
			locale:  "LANG=en_US.UTF-8",
			keymap:  "us",
			layout:  "us",
			model:   "pc105",
			options: "ctrl:nocaps",
		},
	}

	t.Run("captures everything undeclared", func(t *testing.T) {
		withEmptySystemConfig(t)

		src, captured := systemConfigSaveSource(live)
		require.True(t, captured)
		require.Contains(t, src, `fest.Timedate("America/New_York", true)`)
		require.Contains(t, src, `fest.Locale("en_US.UTF-8 UTF-8")`)
		require.Contains(t, src, `fest.Keyboard("us", "us", "pc105", "", "ctrl:nocaps")`)
	})

	t.Run("LANG is found wherever localectl lists it", func(t *testing.T) {
		withEmptySystemConfig(t)
		live := live
		live.locale.locale = "LC_TIME=de_DE.UTF-8 LANG=ja_JP.UTF-8"

		src, captured := systemConfigSaveSource(live)
		require.True(t, captured)
		require.Contains(t, src, `fest.Locale("ja_JP.UTF-8 UTF-8")`)
	})

	t.Run("unknown NTP state is not captured as disabled", func(t *testing.T) {
		withEmptySystemConfig(t)
		live := live
		live.ntpKnown = false

		src, captured := systemConfigSaveSource(live)
		require.True(t, captured, "locale and keyboard still capture")
		require.NotContains(t, src, "fest.Timedate",
			"a guessed NTP value could disable NTP on the next apply")
	})

	t.Run("skips settings the user already declared", func(t *testing.T) {
		withEmptySystemConfig(t)
		systemConfig.Timezone = "UTC"

		src, captured := systemConfigSaveSource(live)
		require.True(t, captured)
		require.NotContains(t, src, "fest.Timedate")
		require.Contains(t, src, "fest.Locale")
		require.Contains(t, src, "fest.Keyboard")
	})

	t.Run("nothing live means nothing captured", func(t *testing.T) {
		withEmptySystemConfig(t)

		src, captured := systemConfigSaveSource(liveSystemConfig{timezone: "n/a"})
		require.False(t, captured)
		require.NotContains(t, src, "fest.")
	})
}
