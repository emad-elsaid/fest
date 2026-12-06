package fest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// SystemdBugFakeSystemctl writes a fake "systemctl" onto PATH. It keeps the set
// of enabled units in a state file so cache behaviour can be observed without
// root or a real systemd instance.
func SystemdBugFakeSystemctl(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	require.NoError(t, os.WriteFile(state, []byte("foo.service enabled\n"), 0644))

	script := "#!/bin/sh\n" +
		fmt.Sprintf("STATE=%q\n", state) +
		"[ \"$1\" = \"--user\" ] && shift\n" +
		"case \"$1\" in\n" +
		"  list-unit-files) [ -f \"$STATE\" ] && cat \"$STATE\" ;;\n" +
		"  enable)\n" +
		"    shift\n" +
		"    for u in \"$@\"; do\n" +
		"      case \"$u\" in --*) continue ;; esac\n" +
		"      printf '%s enabled\\n' \"$u\" >> \"$STATE\"\n" +
		"    done ;;\n" +
		"esac\n" +
		"exit 0\n"

	require.NoError(t, os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	previous := systemdUnitsFromSystemctl
	systemdUnitsFromSystemctl = true
	t.Cleanup(func() { systemdUnitsFromSystemctl = previous })

	return state
}

// TestCallbacksInvalidateSystemdCache verifies that running a lifecycle callback
// drops the systemd unit cache so state changed since the last listing is seen.
func TestCallbacksInvalidateSystemdCache(t *testing.T) {
	state := SystemdBugFakeSystemctl(t)
	invalidateSystemd()

	manager := &systemdManager{
		resource: ResourceUserServices,
		unitType: "service",
		user:     true,
		wanted:   &[]string{},
	}
	_, err := manager.ListInstalled()
	require.NoError(t, err)

	file, err := os.OpenFile(state, os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	_, err = file.WriteString("bar.timer enabled\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	const resource ResourceName = "systemd-cache-invalidation-test"
	After(resource, func() {})
	t.Cleanup(func() {
		callbacks.Lock()
		delete(callbacks.after, string(resource))
		callbacks.Unlock()
	})
	runCallbacks(resource, callbackAfter)

	units, err := systemctlUnits("timer", true)
	require.NoError(t, err)
	require.Equal(t, []string{"bar"}, units,
		"the timer manager must see units enabled by a callback")
}

// TestSystemdBugInstallInvalidatesCache demonstrates that a systemd manager's
// memoized installed list is never invalidated by Install/Uninstall, so the
// "refresh after install" in syncMgr silently returns stale data.
func TestSystemdBugInstallInvalidatesCache(t *testing.T) {
	SystemdBugFakeSystemctl(t)
	invalidateSystemd()

	mgr := &systemdManager{
		resource: ResourceUserServices,
		unitType: "service",
		user:     true,
		wanted:   &[]string{"foo", "bar"},
	}

	before, err := mgr.ListInstalled()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"foo"}, before)

	require.NoError(t, mgr.Install([]string{"bar"}))

	after, err := mgr.ListInstalled()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"foo", "bar"}, after,
		"ListInstalled must reflect units enabled by Install; the installed list cache has to be invalidated by mutations")
}
