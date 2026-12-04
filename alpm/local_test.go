package alpm

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func neverIgnore(string, []string) bool { return false }

func TestLoadLocalDB(t *testing.T) {
	dbPath := t.TempDir()

	writeLocalDesc(t, dbPath, "foo-1.0-1", `%NAME%
foo
%VERSION%
1.0-1
%DEPENDS%
bar>=1.0
baz
%PROVIDES%
virtual=1.0
`)
	writeLocalDesc(t, dbPath, "bar-2.0-1", `%NAME%
bar
%VERSION%
2.0-1`)

	// A file where a package directory is expected must be ignored.
	require.NoError(t, os.WriteFile(filepath.Join(dbPath, "local", "stray"), []byte("x"), 0o644))

	db, err := LoadLocalDB(dbPath, neverIgnore, nil)
	require.NoError(t, err)

	pkgs := db.PkgCache().Slice()
	require.Len(t, pkgs, 2)

	foo := db.Pkg("foo")
	require.NotNil(t, foo)
	require.Equal(t, "1.0-1", foo.Version())
	require.Equal(t, []Depend{ParseDepend("bar>=1.0"), ParseDepend("baz")}, foo.Depends().Slice())
	require.Equal(t, []Depend{ParseDepend("virtual=1.0")}, foo.Provides().Slice())
	require.Equal(t, PkgReasonExplicit, foo.Reason())
}

func TestLoadLocalDBMarksDependencies(t *testing.T) {
	dbPath := t.TempDir()

	writeLocalDesc(t, dbPath, "foo-1.0-1", "%NAME%\nfoo\n")
	writeLocalDesc(t, dbPath, "bar-2.0-1", "%NAME%\nbar\n%REASON%\n1\n")

	db, err := LoadLocalDB(dbPath, neverIgnore, nil)
	require.NoError(t, err)

	require.Equal(t, PkgReasonExplicit, db.Pkg("foo").Reason())
	require.Equal(t, PkgReasonDepend, db.Pkg("bar").Reason())
}

func TestLoadLocalDBRejectsUnreadableEntry(t *testing.T) {
	dbPath := t.TempDir()
	writeLocalDesc(t, dbPath, "foo-1.0-1", "%NAME%\nfoo\n")

	// A package directory without a desc file would silently drop its
	// dependencies, so it must fail the strict read.
	require.NoError(t, os.MkdirAll(filepath.Join(dbPath, "local", "broken-1.0-1"), 0o755))

	_, err := LoadLocalDB(dbPath, neverIgnore, nil)
	require.Error(t, err)
}

func TestLoadLocalDBMissingDatabase(t *testing.T) {
	_, err := LoadLocalDB(filepath.Join(t.TempDir(), "missing"), neverIgnore, nil)
	require.ErrorIs(t, err, ErrNoDatabase)
}

func writeLocalDesc(t *testing.T, dbPath, dir, contents string) {
	t.Helper()

	path := filepath.Join(dbPath, "local", dir)
	require.NoError(t, os.MkdirAll(path, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(path, "desc"), []byte(contents), 0o644))
}
