package fest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHostnameDeclaration(t *testing.T) {
	original := wantedHostname
	t.Cleanup(func() { wantedHostname = original })

	Hostname("  mybox ")
	require.Equal(t, "mybox", wantedHostname, "declarations are trimmed")

	Hostname("")
	require.Equal(t, "mybox", wantedHostname, "empty declarations are ignored")

	Hostname("two words")
	require.Equal(t, "mybox", wantedHostname, "whitespace inside a hostname is rejected")

	Hostname("we/ird")
	require.Equal(t, "mybox", wantedHostname, "slashes are rejected")
}

func TestHostnameListInstalledMatchingOnly(t *testing.T) {
	originalPath := hostnamePath
	hostnamePath = filepath.Join(t.TempDir(), "hostname")
	t.Cleanup(func() { hostnamePath = originalPath })
	require.NoError(t, os.WriteFile(hostnamePath, []byte("oldbox\n"), 0644))

	original := wantedHostname
	t.Cleanup(func() { wantedHostname = original })

	h := hostnameManager{}

	// A differing hostname reads as "to install", never as an uninstall candidate.
	wantedHostname = "newbox"
	installed, err := h.ListInstalled()
	require.NoError(t, err)
	require.Empty(t, installed)

	wantedHostname = "oldbox"
	installed, err = h.ListInstalled()
	require.NoError(t, err)
	require.Equal(t, []string{"oldbox"}, installed)
}

func TestHostnameInstall(t *testing.T) {
	original := setHostname
	var got string
	setHostname = func(name string) error {
		got = name
		return nil
	}
	t.Cleanup(func() { setHostname = original })

	require.NoError(t, hostnameManager{}.Install([]string{"mybox"}))
	require.Equal(t, "mybox", got)
}

func TestHostnameUninstallIsNoop(t *testing.T) {
	require.NoError(t, hostnameManager{}.Uninstall([]string{"mybox"}))
}

func TestHostnameSaveAsGo(t *testing.T) {
	originalPath := hostnamePath
	hostnamePath = filepath.Join(t.TempDir(), "hostname")
	t.Cleanup(func() { hostnamePath = originalPath })

	original := wantedHostname
	t.Cleanup(func() { wantedHostname = original })
	wantedHostname = ""

	h := hostnameManager{}

	t.Run("captures current", func(t *testing.T) {
		require.NoError(t, os.WriteFile(hostnamePath, []byte("mybox\n"), 0644))
		t.Chdir(t.TempDir())

		require.NoError(t, h.SaveAsGo(h.Wanted()))

		content, err := os.ReadFile("save_hostname.go")
		require.NoError(t, err)
		require.Contains(t, string(content), "fest.Hostname(")
		require.Contains(t, string(content), `"mybox",`)
	})

	t.Run("skips already declared", func(t *testing.T) {
		require.NoError(t, os.WriteFile(hostnamePath, []byte("mybox\n"), 0644))
		t.Chdir(t.TempDir())

		require.NoError(t, h.SaveAsGo([]string{"mybox"}))

		_, err := os.Stat("save_hostname.go")
		require.ErrorIs(t, err, os.ErrNotExist, "an already-declared hostname must not be saved")
	})

	t.Run("skips default localhost", func(t *testing.T) {
		require.NoError(t, os.WriteFile(hostnamePath, []byte("localhost\n"), 0644))
		t.Chdir(t.TempDir())

		require.NoError(t, h.SaveAsGo(h.Wanted()))

		_, err := os.Stat("save_hostname.go")
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}
