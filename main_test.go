package fest

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMainBugHelperProcess is the child half of the help-flag test. It
// re-executes this test binary with a controlled os.Args and invokes Main(),
// which reads flags and may call os.Exit, so it cannot be run in-process.
func TestMainBugHelperProcess(t *testing.T) {
	if os.Getenv("MAIN_BUG_HELPER") != "1" {
		t.Skip("helper process only")
	}

	os.Args = strings.Fields(os.Getenv("MAIN_BUG_ARGS"))
	// Fresh flag set so the test binary's own -test.* flags are not visible.
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	Main()
	os.Exit(0)
}

// TestMainBugHelpFlagsPrintFestUsage demonstrates that the explicit
// "--help"/"-h" branch in Main was unreachable: flag.Parse()
// consumes those tokens first, prints the flag package's stub "Usage of
// <binary>:" banner and exits 0 before Main ever looks at the command.
//
// Contract (from Main's own code): `help`, `--help` and `-h` must all print
// fest's usage text.
func TestMainBugHelpFlagsPrintFestUsage(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		t.Run(arg, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestMainBugHelperProcess$")
			cmd.Env = append(os.Environ(),
				"MAIN_BUG_HELPER=1",
				"MAIN_BUG_ARGS=fest "+arg,
			)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "help flag should exit successfully, output: %s", out)
			require.Contains(t, string(out), "Commands:",
				"fest %s must print fest's usage, not the flag package's stub banner", arg)
			require.Contains(t, string(out), "Synchronize system state",
				"fest %s must print fest's usage, not the flag package's stub banner", arg)
		})
	}
}

func TestRequireDir(t *testing.T) {
	tmp := t.TempDir()

	require.NoError(t, requireDir(tmp))

	err := requireDir(filepath.Join(tmp, "missing"))
	require.ErrorContains(t, err, "does not exist")

	file := filepath.Join(tmp, "file")
	require.NoError(t, os.WriteFile(file, nil, 0644))
	err = requireDir(file)
	require.ErrorContains(t, err, "not a directory")
}

// With -yes, confirmations must succeed without a terminal.
func TestAskYesNoAssumeYes(t *testing.T) {
	original := assumeYes
	assumeYes = true
	t.Cleanup(func() { assumeYes = original })

	confirmed, err := askYesNo("Proceed?")
	require.NoError(t, err)
	require.True(t, confirmed)
}

// Regression: flag stops at the first non-flag argument, so `apply -y` needs
// the flag extracted from argv before flag.Parse ever sees the command.
func TestExtractYesFlag(t *testing.T) {
	original := assumeYes
	assumeYes = false
	t.Cleanup(func() { assumeYes = original })

	got := extractYesFlag([]string{"fest", "apply", "-y"})
	require.Equal(t, []string{"fest", "apply"}, got)
	require.True(t, assumeYes, "the flag must be honored after the command")

	assumeYes = false
	got = extractYesFlag([]string{"fest", "-yes", "apply", "--arg"})
	require.Equal(t, []string{"fest", "apply", "--arg"}, got)
	require.True(t, assumeYes, "the flag must be honored before the command")

	assumeYes = false
	got = extractYesFlag([]string{"fest", "diff"})
	require.Equal(t, []string{"fest", "diff"}, got)
	require.False(t, assumeYes, "no flag, no auto-confirm")
}

// allManagers must keep the documented processing order: the built-in prefix
// is fixed and registered managers may only append after it.
func TestAllManagers_Order(t *testing.T) {
	builtinOrder := []ResourceName{
		ResourceSystemConfig,
		ResourceHostname,
		ResourceSysctl,
		ResourcePacmanIgnore,
		ResourcePackages,
		ResourceFlatpak,
		ResourceNpmPackages,
		ResourceGoPackages,
		ResourceRubyGems,
		ResourceUserGroups,
		ResourceBrokenSymlinks,
		ResourceSystemFiles,
		ResourceUserServices,
		ResourceUserTimers,
		ResourceUserSockets,
		ResourceSystemServices,
		ResourceSystemTimers,
		ResourceSystemSockets,
	}

	registerMu.Lock()
	registered := registeredMgrs
	registeredMgrs = nil
	registerMu.Unlock()
	t.Cleanup(func() {
		registerMu.Lock()
		registeredMgrs = registered
		registerMu.Unlock()
	})

	managers := allManagers()
	require.Len(t, managers, len(builtinOrder),
		"registered managers are reset for this test, so allManagers is exactly the built-ins")
	names := make([]ResourceName, len(builtinOrder))
	for i, mgr := range managers[:len(builtinOrder)] {
		names[i] = mgr.ResourceName()
	}
	require.Equal(t, builtinOrder, names)
}
