package fest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseSysctlPair(t *testing.T) {
	key, value := parseSysctlPair(" kernel.foo = 1 ")
	require.Equal(t, "kernel.foo", key)
	require.Equal(t, "1", value)

	key, value = parseSysctlPair("noequals")
	require.Empty(t, key)
	require.Empty(t, value)
}

func TestSysctlMatch(t *testing.T) {
	s := sysctlManager{}

	require.True(t, s.Match("kernel.foo=1", "kernel.foo = 1"), "whitespace must not matter")
	require.False(t, s.Match("kernel.foo=1", "kernel.foo=2"))
	require.False(t, s.Match("kernel.foo=1", "kernel.bar=1"))
	require.True(t, s.Match("malformed", "malformed"), "malformed input only matches itself")
}

func TestParseSysctlFile(t *testing.T) {
	content := "# comment\n\nkernel.a = 1\n  kernel.b=2  \nnot-a-pair\n\n"
	require.Equal(t,
		[]string{"kernel.a=1", "kernel.b=2"},
		parseSysctlFile(content))
}

func TestSysctlContent(t *testing.T) {
	content, err := sysctlContent([]string{"kernel.foo=1", "kernel.bar = 2"})
	require.NoError(t, err)
	require.Equal(t,
		"# Managed by fest; manual edits are overwritten.\nkernel.foo = 1\nkernel.bar = 2\n",
		content)

	_, err = sysctlContent([]string{"bogus"})
	require.ErrorContains(t, err, "invalid sysctl declaration")
}

func TestSysctlListInstalled(t *testing.T) {
	original := sysctlConfPath
	sysctlConfPath = filepath.Join(t.TempDir(), "99-fest.conf")
	t.Cleanup(func() { sysctlConfPath = original })

	t.Run("missing file means nothing installed", func(t *testing.T) {
		installed, err := sysctlManager{}.ListInstalled()
		require.NoError(t, err)
		require.Empty(t, installed)
	})

	t.Run("pairs are read back normalized", func(t *testing.T) {
		require.NoError(t, os.WriteFile(sysctlConfPath, []byte("kernel.a = 1\nkernel.b=2\n"), 0644))
		installed, err := sysctlManager{}.ListInstalled()
		require.NoError(t, err)
		require.Equal(t, []string{"kernel.a=1", "kernel.b=2"}, installed)
	})
}

// Install must converge the managed file to the declaration, dropping stale
// pairs and applying every declared pair live.
func TestSysctlInstallConvergesFile(t *testing.T) {
	originalPath := sysctlConfPath
	sysctlConfPath = filepath.Join(t.TempDir(), "99-fest.conf")
	t.Cleanup(func() { sysctlConfPath = originalPath })

	originalWanted := wantedSysctl
	wantedSysctl = []string{"kernel.foo=1", "kernel.bar = 2"}
	t.Cleanup(func() { wantedSysctl = originalWanted })

	require.NoError(t, os.WriteFile(sysctlConfPath,
		[]byte("# Managed by fest; manual edits are overwritten.\nkernel.foo=9\nkernel.stale=7\n"), 0644))

	fakeSudo(t)

	var applied []string
	originalApply := applySysctlPair
	applySysctlPair = func(key, value string) error {
		applied = append(applied, key+"="+value)
		return nil
	}
	t.Cleanup(func() { applySysctlPair = originalApply })

	s := sysctlManager{}
	require.NoError(t, s.Install([]string{"kernel.foo=1", "kernel.bar=2"}))

	content, err := os.ReadFile(sysctlConfPath)
	require.NoError(t, err)
	require.Equal(t,
		"# Managed by fest; manual edits are overwritten.\nkernel.foo = 1\nkernel.bar = 2\n",
		string(content), "the file must exactly mirror the declaration, stale pairs dropped")
	require.Equal(t, []string{"kernel.foo=1", "kernel.bar=2"}, applied)
}

// SaveAsGo must capture the pairs currently in the managed file.
func TestSysctlSaveAsGo(t *testing.T) {
	originalPath := sysctlConfPath
	sysctlConfPath = filepath.Join(t.TempDir(), "99-fest.conf")
	t.Cleanup(func() { sysctlConfPath = originalPath })
	require.NoError(t, os.WriteFile(sysctlConfPath, []byte("kernel.captured=5\n"), 0644))

	t.Chdir(t.TempDir())

	require.NoError(t, sysctlManager{}.SaveAsGo(nil))

	content, err := os.ReadFile("save_sysctl.go")
	require.NoError(t, err)
	require.Contains(t, string(content), "fest.Sysctl(")
	require.Contains(t, string(content), `"kernel.captured=5",`)
}

// A failed live apply must leave the managed file untouched, so the next
// diff retries instead of treating the declaration as done.
func TestSysctlApplyFailureLeavesFileUnchanged(t *testing.T) {
	originalPath := sysctlConfPath
	sysctlConfPath = filepath.Join(t.TempDir(), "99-fest.conf")
	t.Cleanup(func() { sysctlConfPath = originalPath })

	originalWanted := wantedSysctl
	wantedSysctl = []string{"kernel.foo=1"}
	t.Cleanup(func() { wantedSysctl = originalWanted })

	originalApply := applySysctlPair
	applySysctlPair = func(key, value string) error {
		return os.ErrPermission
	}
	t.Cleanup(func() { applySysctlPair = originalApply })

	require.ErrorIs(t, sysctlManager{}.sync(), os.ErrPermission)

	_, err := os.Stat(sysctlConfPath)
	require.ErrorIs(t, err, os.ErrNotExist,
		"the file must not claim a declaration whose live apply failed")
}

// With no declarations, the managed file is removed rather than left as a stub.
func TestSysctlRemovesFileWhenEmpty(t *testing.T) {
	originalPath := sysctlConfPath
	sysctlConfPath = filepath.Join(t.TempDir(), "99-fest.conf")
	t.Cleanup(func() { sysctlConfPath = originalPath })
	require.NoError(t, os.WriteFile(sysctlConfPath, []byte("kernel.stale=1\n"), 0644))

	originalWanted := wantedSysctl
	wantedSysctl = nil
	t.Cleanup(func() { wantedSysctl = originalWanted })

	fakeSudo(t)
	require.NoError(t, sysctlManager{}.sync())

	_, err := os.Stat(sysctlConfPath)
	require.ErrorIs(t, err, os.ErrNotExist)
}

// Newlines would inject extra declarations; they must be rejected up front.
func TestSysctlDeclarationRejectsNewlines(t *testing.T) {
	original := wantedSysctl
	wantedSysctl = nil
	t.Cleanup(func() { wantedSysctl = original })

	Sysctl("kernel.a=1\nkernel.b=2")
	require.Empty(t, wantedSysctl)
}

// The preview must tell a value change apart from a real removal.
func TestSysctlUninstallPreview(t *testing.T) {
	originalWanted := wantedSysctl
	wantedSysctl = []string{"kernel.foo=1"}
	t.Cleanup(func() { wantedSysctl = originalWanted })

	preview := sysctlManager{}.UninstallPreview([]string{"kernel.foo=9", "kernel.stale=7"})
	require.Equal(t, "superseded by a new declared value", preview["kernel.foo=9"])
	require.Equal(t, "remove from 99-fest.conf", preview["kernel.stale=7"])
}
