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

func TestMatchVersion(t *testing.T) {
	tests := []struct {
		name     string
		want     string
		have     string
		expected bool
	}{
		{"same name no versions", "pkg", "pkg", true},
		{"want without version matches any", "pkg", "pkg@1.2.3", true},
		{"have without version matches any", "pkg@1.0", "pkg", true},
		{"same version matches", "pkg@1.0", "pkg@1.0", true},
		{"different version does not match", "pkg@1.0", "pkg@2.0", false},
		{"latest matches concrete", "pkg@latest", "pkg@2.0", true},
		{"different name does not match", "pkg", "other", false},
		{"name with at-sign keeps last separator", "a@b", "a@b", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.expected, matchVersion(tc.want, tc.have, splitVer))
		})
	}
}

// unlockedItems must drop locked specs and keep the rest in order.
func TestUnlockedItems(t *testing.T) {
	wanted := []string{"a", "b@1.0.0", "c", "d@latest"}
	got := unlockedItems(wanted, splitVer)
	require.Equal(t, []string{"a", "c", "d@latest"}, got)
}

func TestUniq(t *testing.T) {
	require.Equal(t, []string{"a", "b"}, uniq([]string{"a", "b", "a", "b", "a"}))
	require.Empty(t, uniq(nil))
	require.Equal(t, []string{"x"}, uniq([]string{"x", "x", "x"}))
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

// keepPackages must survive circular and self-referential dependency graphs.
func TestKeepPackages_Cycles(t *testing.T) {
	t.Run("circular dependencies are handled", func(t *testing.T) {
		deps := map[string][]string{
			"pkg-a": {"pkg-b"},
			"pkg-b": {"pkg-c"},
			"pkg-c": {"pkg-a"},
		}
		expected := map[string]bool{"pkg-a": true, "pkg-b": true, "pkg-c": true}

		require.Equal(t, expected, keepPackages([]string{"pkg-a"}, deps))
	})

	t.Run("self-referential dependency is handled", func(t *testing.T) {
		deps := map[string][]string{"pkg-a": {"pkg-a"}}
		expected := map[string]bool{"pkg-a": true}

		require.Equal(t, expected, keepPackages([]string{"pkg-a"}, deps))
	})
}

// fakeSudo installs a `sudo` shim at the front of PATH so code paths that
// shell out to sudo can execute without real root: the shim no-ops sudo's
// auth probes and otherwise runs the command as the current user.
func fakeSudo(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$1\" in -n|-v) exit 0 ;; esac\nexec \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(bin, "sudo"), []byte(script), 0755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestSubtractAndIntersect(t *testing.T) {
	fake := &fakeManager{installed: nil, explicit: nil}

	require.Equal(t, []string{"a", "c"}, subtract(fake, []string{"a", "b", "c"}, []string{"b"}))
	require.Equal(t, []string{"b"}, intersect(fake, []string{"a", "b"}, []string{"b", "d"}))

	// subtract must not mutate the input slice.
	in := []string{"a", "b", "c"}
	_ = subtract(fake, in, []string{"b"})
	require.Equal(t, []string{"a", "b", "c"}, in)
}

// writeGoFile must emit a compiling init() that redeclares the saved items.
func TestWriteGoFile(t *testing.T) {
	t.Chdir(t.TempDir())

	require.NoError(t, writeGoFile("services.go", "Service", []string{"docker", "sshd"}))

	content, err := os.ReadFile("save_services.go")
	require.NoError(t, err)
	require.Contains(t, string(content), "func init() {")
	require.Contains(t, string(content), "fest.Service(")
	require.Contains(t, string(content), `"docker",`)

	// writeSaved skips the file entirely when there is nothing to save.
	require.NoError(t, writeSaved("System services", "no_saves.go", "Service", nil))
	_, err = os.Stat("save_no_saves.go")
	require.ErrorIs(t, err, os.ErrNotExist, "nothing to save must not write a file")
}

func TestEnabledInDirs(t *testing.T) {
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

	units, err := enabledInDirs([]string{configDir}, []string{unitDir})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"docker", "getty@", "sddm", "real"}, units["service"])
	require.Empty(t, units["timer"])
	require.NotContains(t, units, "wants")
}

func TestEnabledInDirsMissingConfigDirs(t *testing.T) {
	_, err := enabledInDirs([]string{filepath.Join(t.TempDir(), "missing")}, nil)
	require.ErrorIs(t, err, errNoUnitConfigDirs)
}
