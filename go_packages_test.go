package fest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// buildTool compiles a tiny real Go module and returns its binary path.
func buildTool(t *testing.T, module string) string {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"),
		[]byte("module "+module+"\n\ngo 1.21\n"), 0644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "cmd"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cmd", "main.go"),
		[]byte("package main\nfunc main() {}\n"), 0644))

	bin := filepath.Join(dir, filepath.Base(module))
	cmd := exec.Command("go", "build", "-o", bin, "./cmd")
	cmd.Dir = dir
	require.NoError(t, cmd.Run(), "go build should produce a real binary")
	return bin
}

// binaryModule reads the module path from a binary the go tool actually built.
func TestBinaryModule(t *testing.T) {
	if missingCmd("go") {
		t.Skip("go not available")
	}

	bin := buildTool(t, "example.com/tool")

	g := goPackages{}
	spec, err := g.binaryModule(bin)
	require.NoError(t, err)
	require.Equal(t, "example.com/tool/cmd@latest", spec,
		"a locally built binary reports its package path with the devel version mapped to latest")
}

// Uninstall removes the real binary of the module it names and leaves
// unrelated binaries alone.
func TestGoPackages_UninstallRemovesMatchingBinary(t *testing.T) {
	if missingCmd("go") {
		t.Skip("go not available")
	}

	binDir := t.TempDir()
	t.Setenv("GOBIN", binDir)

	tool := buildTool(t, "example.com/tool")
	other := buildTool(t, "example.com/other")
	require.NoError(t, os.Rename(tool, filepath.Join(binDir, "tool")))
	require.NoError(t, os.Rename(other, filepath.Join(binDir, "other")))

	goListCache.invalidate()
	g := goPackages{}
	installed, err := g.ListInstalled()
	require.NoError(t, err)
	require.Contains(t, installed, "example.com/tool/cmd@latest")
	require.Contains(t, installed, "example.com/other/cmd@latest")

	// Unversioned want exercises the fuzzy Match path against tool/cmd@latest.
	require.NoError(t, g.Uninstall([]string{"example.com/tool/cmd"}))

	_, err = os.Stat(filepath.Join(binDir, "tool"))
	require.ErrorIs(t, err, os.ErrNotExist, "the matching binary must be removed")
	_, err = os.Stat(filepath.Join(binDir, "other"))
	require.NoError(t, err, "unrelated binaries must stay")
}

// goBin must derive the default binary directory the same way the go command
// does: $GOBIN if set, otherwise the *first* element of a path-list $GOPATH
// joined with "bin", otherwise $HOME/go/bin.
func TestGoPackagesBugGoBinMultiEntryGopath(t *testing.T) {
	t.Setenv("GOBIN", "")
	t.Setenv("GOPATH", "/first"+string(os.PathListSeparator)+"/second")

	g := goPackages{}
	got, err := g.goBin()
	require.NoError(t, err)
	require.Equal(t, filepath.Join("/first", "bin"), got)
}
