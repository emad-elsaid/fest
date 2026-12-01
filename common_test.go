package fest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsVersionLocked(t *testing.T) {
	tests := []struct {
		name     string
		version  string
		expected bool
	}{
		{"empty version is not locked", "", false},
		{"whitespace version is not locked", "   ", false},
		{"latest is not locked", "latest", false},
		{"latest with whitespace is not locked", " latest ", false},
		{"exact version is locked", "1.0.0", true},
		{"exact version with whitespace is locked", " 1.0.0 ", true},
		{"pessimistic constraint is locked", "~>1.0", true},
		{"minimum constraint is locked", ">=1.0.0", true},
		{"equality constraint is locked", "=1.0.0", true},
		{"version with platform suffix is locked", "1.16.0 x86_64-linux", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isVersionLocked(tc.version); got != tc.expected {
				t.Errorf("isVersionLocked(%q) = %v, want %v", tc.version, got, tc.expected)
			}
		})
	}
}

// TestCommonBugAddUniqueDuplicateItemsWithinOneCall documents that addUnique
// must not append the same item twice when it is passed more than once in a
// single call (e.g. fest.Package("vim", "vim")).
func TestCommonBugAddUniqueDuplicateItemsWithinOneCall(t *testing.T) {
	var s []string
	addUnique(&s, "a", "a")
	require.Equal(t, []string{"a"}, s)
}

func TestCommonBugAddUniqueDuplicateItemsWithExisting(t *testing.T) {
	s := []string{"b"}
	addUnique(&s, "a", "b", "a")
	require.Equal(t, []string{"b", "a"}, s)
}

func TestEnabledUnitsInDirs(t *testing.T) {
	unitDir := t.TempDir()
	configDir := t.TempDir()

	unit := func(name string) string {
		t.Helper()
		path := filepath.Join(unitDir, name)
		require.NoError(t, os.WriteFile(path, nil, 0o644))
		return path
	}
	link := func(dir, name, target string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Join(configDir, dir), 0o755))
		require.NoError(t, os.Symlink(target, filepath.Join(configDir, dir, name)))
	}

	link("multi-user.target.wants", "docker.service", unit("docker.service"))
	link("multi-user.target.wants", "getty@tty1.service", unit("getty@.service"))
	link(".", "display-manager.service", unit("sddm.service"))
	link(".", "masked.service", "/dev/null")
	link("multi-user.target.wants", "masked.service", unit("masked.service"))
	link("multi-user.target.wants", "dangling.service", filepath.Join(unitDir, "missing.service"))

	// A .wants dir that is itself a symlink must still be scanned.
	require.NoError(t, os.MkdirAll(filepath.Join(unitDir, "custom.wants"), 0o755))
	require.NoError(t, os.Symlink(unit("real.service"), filepath.Join(unitDir, "custom.wants", "real.service")))
	require.NoError(t, os.Symlink(filepath.Join(unitDir, "custom.wants"), filepath.Join(configDir, "custom.target.wants")))

	units, err := enabledUnitsInDirs([]string{configDir}, []string{unitDir})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"docker", "getty@", "sddm", "real"}, units["service"])
	require.Empty(t, units["timer"])
	require.NotContains(t, units, "wants")
}

func TestEnabledUnitsInDirsMissingConfigDirs(t *testing.T) {
	_, err := enabledUnitsInDirs([]string{filepath.Join(t.TempDir(), "missing")}, nil)
	require.ErrorIs(t, err, errNoUnitConfigDirs)
}
