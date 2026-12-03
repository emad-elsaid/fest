package fest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFilterBrokenSymlinks_IgnoreFilesMatchesPartialNames tests that ignore
// rules match exact file names, not suffixes of them.
func TestFilterBrokenSymlinks_IgnoreFilesMatchesPartialNames(t *testing.T) {
	tmpDir := t.TempDir()

	// Create broken symlinks with names similar to ignored files
	// "MySingletonCookie" ends with "SingletonCookie" which is in ignoreFiles
	brokenPrefixedSymlink := filepath.Join(tmpDir, "MySingletonCookie")
	require.NoError(t, os.Symlink("/nonexistent/target1", brokenPrefixedSymlink))

	brokenNormalSymlink := filepath.Join(tmpDir, "normal_link")
	require.NoError(t, os.Symlink("/nonexistent/target2", brokenNormalSymlink))

	broken := brokenLinks([]string{brokenPrefixedSymlink, brokenNormalSymlink})

	// Ignore rules must match the exact file name, not a suffix of it.
	require.Len(t, broken, 2, "Both broken symlinks should be included")
	require.Contains(t, broken, brokenPrefixedSymlink,
		"MySingletonCookie should not be ignored just because it ends with 'SingletonCookie'")
	require.Contains(t, broken, brokenNormalSymlink)
}

// TestBrokenLinksReportsNonENOENTFailures covers ELOOP and ENOTDIR failures.
func TestBrokenLinksReportsNonENOENTFailures(t *testing.T) {
	dir := t.TempDir()

	// Self-referential symlink: os.Stat returns ELOOP, not ENOENT.
	loop := filepath.Join(dir, "loop")
	require.NoError(t, os.Symlink(loop, loop))

	// Symlink through a regular file: os.Stat returns ENOTDIR, not ENOENT.
	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))
	throughFile := filepath.Join(dir, "through_file")
	require.NoError(t, os.Symlink(filepath.Join(file, "child"), throughFile))

	// A healthy symlink must not be reported.
	target := filepath.Join(dir, "target")
	require.NoError(t, os.WriteFile(target, []byte("x"), 0o644))
	healthy := filepath.Join(dir, "healthy")
	require.NoError(t, os.Symlink(target, healthy))

	stdin := []string{loop, throughFile, healthy}

	broken := brokenLinks(stdin)
	require.Contains(t, broken, loop, "a symlink loop is broken and must be reported")
	require.Contains(t, broken, throughFile, "a symlink through a non-directory is broken and must be reported")
	require.NotContains(t, broken, healthy, "a healthy symlink must not be reported")
}

func TestBrokenLinksMany(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	require.NoError(t, os.WriteFile(target, []byte("x"), 0o644))

	var links []string
	for i := range 40 {
		link := filepath.Join(dir, fmt.Sprintf("link%02d", i))
		dest := target
		if i%2 == 0 {
			dest = filepath.Join(dir, "missing")
		}
		require.NoError(t, os.Symlink(dest, link))
		links = append(links, link)
	}

	require.Len(t, brokenLinks(links), 20)
}

func TestBrokenLinksSkipsUnreadableTargets(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	require.NoError(t, os.MkdirAll(locked, 0o755))
	target := filepath.Join(locked, "target")
	require.NoError(t, os.WriteFile(target, []byte("x"), 0o644))
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(target, link))
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	require.NotContains(t, brokenLinks([]string{link}), link)
}
