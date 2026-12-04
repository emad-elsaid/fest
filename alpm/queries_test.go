package alpm

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRepoPackageExists(t *testing.T) {
	if _, err := os.Stat("/var/lib/pacman/sync"); err != nil {
		t.Skip("no pacman sync database")
	}

	require.True(t, RepoPackageExists("pacman"))
	require.False(t, RepoPackageExists("fest-definitely-not-a-package"))
}

func TestGroupPackages(t *testing.T) {
	if _, err := os.Stat("/var/lib/pacman/sync"); err != nil {
		t.Skip("no pacman sync database")
	}

	names, err := GroupPackages("plasma")
	require.NoError(t, err)
	require.NotEmpty(t, names)

	_, err = GroupPackages("fest-definitely-not-a-group")
	require.Error(t, err)
}
