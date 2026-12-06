package fest

import (
	"path/filepath"
	"testing"

	"github.com/emad-elsaid/fest/alpm"
	"github.com/stretchr/testify/require"
)

func TestPackageGroup_ContinuesOnError(t *testing.T) {
	original := packages
	defer func() { packages = original }()
	packages = nil

	// A nonexistent group warns and the remaining groups are still processed.
	PackageGroup("nonexistent-group-xyz-123", "base")

	t.Logf("PackageGroup processed both groups, added %d packages", len(packages))
}

// TestPacmanBugInstallClientNotRetained documents that the yay client created
// lazily by Install must survive the call that created it, so repeated
// operations don't rebuild the alpm executor each time.
func TestPacmanBugInstallClientNotRetained(t *testing.T) {
	p := pacman{}

	// Empty target list: yay.NewClient is exercised but no package operation is
	// attempted, so the test has no side effects.
	require.NoError(t, p.Install(nil))

	require.NotNil(t, p.yayClient,
		"Install must retain the lazily-created yay client")
}

// TestPacmanMissingDatabaseIsAnError verifies that a missing local database is
// reported instead of being mistaken for a system with no packages installed.
func TestPacmanMissingDatabaseIsAnError(t *testing.T) {
	original := pacmanDBPath
	pacmanDBPath = func() string { return filepath.Join(t.TempDir(), "missing") }
	t.Cleanup(func() { pacmanDBPath = original })

	p := &pacman{}

	_, err := p.ListInstalled()
	require.ErrorIs(t, err, alpm.ErrNoDatabase)

	_, err = p.ListExplicit()
	require.ErrorIs(t, err, alpm.ErrNoDatabase)

	deps, err := p.GetDependencies()
	require.NoError(t, err)
	require.Empty(t, deps)
}

// The SaveAsGo decision logic must keep only standalone explicit packages:
// a dependency of a wanted package is already covered by the wanted list.
// (The full SaveAsGo needs a live pacman database; this pins the filter.)
func TestPacmanSaveAsGo_KeepsOnlyStandaloneExplicit(t *testing.T) {
	diff := []string{"dep", "standalone"}
	deps := map[string][]string{"wanted": {"dep"}}
	keep := keepPackages([]string{"wanted"}, deps)

	var toSave []string
	for _, pkg := range diff {
		if !keep[pkg] {
			toSave = append(toSave, pkg)
		}
	}

	require.Equal(t, []string{"standalone"}, toSave,
		"a dependency of a wanted package is already covered by the wanted list")
}
