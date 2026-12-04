package alpm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	pacmanconf "github.com/Morganamilo/go-pacmanconf"
	"github.com/stretchr/testify/require"
)

func TestLoadConfigDefaults(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "pacman.conf")
	require.NoError(t, os.WriteFile(confPath,
		[]byte("[options]\nArchitecture = auto\n[core]\nServer = mirror\n"), 0o644))

	conf, err := LoadConfig(confPath, "/")
	require.NoError(t, err)

	require.Equal(t, "/", conf.RootDir)
	require.Equal(t, DefaultDBPath, conf.DBPath)
	require.Equal(t, []string{"/var/cache/pacman/pkg/"}, conf.CacheDir)
	require.Equal(t, []string{"/etc/pacman.d/hooks/"}, conf.HookDir)
	require.Equal(t, "/etc/pacman.d/gnupg/", conf.GPGDir)
	require.Equal(t, "/var/log/pacman.log", conf.LogFile)
	require.Equal(t, []string{"KeepInstalled"}, conf.CleanMethod)
	require.NotEqual(t, "auto", conf.Architecture[0])
	require.Equal(t, []string{"All"}, conf.Repos[0].Usage)
	require.Equal(t,
		[]string{"PackageRequired", "PackageTrustedOnly", "DatabaseRequired", "DatabaseTrustedOnly"},
		conf.SigLevel)
}

func TestLoadConfigRootPrefixedPaths(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "pacman.conf")
	require.NoError(t, os.WriteFile(confPath, []byte("[options]\n"), 0o644))

	conf, err := LoadConfig(confPath, "/mnt")
	require.NoError(t, err)

	require.Equal(t, "/mnt", conf.RootDir)
	require.Equal(t, "/mnt/var/lib/pacman", conf.DBPath)
	require.Equal(t, "/mnt/var/log/pacman.log", conf.LogFile)
	require.Equal(t, []string{"/var/cache/pacman/pkg/"}, conf.CacheDir)
}

func TestLoadConfigSplitsRepeatingOptions(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "pacman.conf")
	require.NoError(t, os.WriteFile(confPath, []byte(
		"[options]\nHoldPkg = pacman glibc\nIgnorePkg = foo bar\nSigLevel = Optional TrustAll\n"), 0o644))

	conf, err := LoadConfig(confPath, "/")
	require.NoError(t, err)

	require.Equal(t, []string{"pacman", "glibc"}, conf.HoldPkg)
	require.Equal(t, []string{"foo", "bar"}, conf.IgnorePkg)
	require.Equal(t,
		[]string{"PackageOptional", "PackageTrustAll", "DatabaseOptional", "DatabaseTrustAll"},
		conf.SigLevel)
}

// TestLoadConfigMatchesPacmanConf compares the pure Go loader against the
// pacman-conf binary when it is available.
func TestLoadConfigMatchesPacmanConf(t *testing.T) {
	binary, err := exec.LookPath("pacman-conf")
	if err != nil {
		t.Skip("pacman-conf not installed")
	}

	confPath := filepath.Join(t.TempDir(), "pacman.conf")
	require.NoError(t, os.WriteFile(confPath, []byte(`[options]
DBPath = /var/lib/pacman
CacheDir = /var/cache/pacman/pkg
LogFile = /var/log/pacman.log
GPGDir = /etc/pacman.d/gnupg
HookDir = /etc/pacman.d/hooks
HoldPkg = pacman glibc
IgnorePkg = foo bar
IgnoreGroup = baz
Architecture = auto
XferCommand = /usr/bin/curl -o %o %u
NoUpgrade = etc/foo
NoExtract = usr/share/doc/*
CleanMethod = KeepCurrent
SigLevel = Optional TrustAll
LocalFileSigLevel = Required
RemoteFileSigLevel = Never
UseSyslog
Color
CheckSpace
VerbosePkgLists
DisableDownloadTimeout
[core]
Server = https://example.com/core
Usage = Sync Search
[extra]
Server = https://example.com/extra
`), 0o644))

	out, err := exec.Command(binary, "--config", confPath, "--root", "/").Output()
	require.NoError(t, err)

	want, err := pacmanconf.Parse(string(out))
	require.NoError(t, err)

	got, err := LoadConfig(confPath, "/")
	require.NoError(t, err)

	normalizePaths(want)
	normalizePaths(got)

	require.Equal(t, want.RootDir, got.RootDir)
	require.Equal(t, want.DBPath, got.DBPath)
	require.Equal(t, want.CacheDir, got.CacheDir)
	require.Equal(t, want.HookDir, got.HookDir)
	require.Equal(t, want.GPGDir, got.GPGDir)
	require.Equal(t, want.LogFile, got.LogFile)
	require.Equal(t, want.HoldPkg, got.HoldPkg)
	require.Equal(t, want.IgnorePkg, got.IgnorePkg)
	require.Equal(t, want.IgnoreGroup, got.IgnoreGroup)
	require.Equal(t, want.Architecture, got.Architecture)
	require.Equal(t, want.XferCommand, got.XferCommand)
	require.Equal(t, want.NoUpgrade, got.NoUpgrade)
	require.Equal(t, want.NoExtract, got.NoExtract)
	require.Equal(t, want.CleanMethod, got.CleanMethod)
	require.Equal(t, want.SigLevel, got.SigLevel)
	require.Equal(t, want.LocalFileSigLevel, got.LocalFileSigLevel)
	require.Equal(t, want.RemoteFileSigLevel, got.RemoteFileSigLevel)
	require.Equal(t, want.UseSyslog, got.UseSyslog)
	require.Equal(t, want.Color, got.Color)
	require.Equal(t, want.CheckSpace, got.CheckSpace)
	require.Equal(t, want.VerbosePkgLists, got.VerbosePkgLists)
	require.Equal(t, want.DisableDownloadTimeout, got.DisableDownloadTimeout)

	require.Len(t, got.Repos, len(want.Repos))
	for i := range want.Repos {
		require.Equal(t, want.Repos[i].Name, got.Repos[i].Name)
		require.Equal(t, want.Repos[i].Usage, got.Repos[i].Usage)
	}
}

// normalizePaths strips trailing slashes so versions of pacman that keep them
// compare equal.
func normalizePaths(conf *pacmanconf.Config) {
	trim := func(path string) string {
		if path == "/" {
			return path
		}

		return strings.TrimSuffix(path, "/")
	}

	conf.RootDir = trim(conf.RootDir)
	conf.DBPath = trim(conf.DBPath)
	conf.GPGDir = trim(conf.GPGDir)
	conf.LogFile = trim(conf.LogFile)

	for i, path := range conf.CacheDir {
		conf.CacheDir[i] = trim(path)
	}

	for i, path := range conf.HookDir {
		conf.HookDir[i] = trim(path)
	}
}

func TestDBPath(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "pacman.conf")

	require.NoError(t, os.WriteFile(confPath,
		[]byte("[options]\nDBPath = /custom/pacman\n"), 0o644))
	require.Equal(t, "/custom/pacman", dbPath(confPath))

	require.NoError(t, os.WriteFile(confPath, []byte("[options]\n"), 0o644))
	require.Equal(t, DefaultDBPath, dbPath(confPath))

	require.Equal(t, DefaultDBPath, dbPath(filepath.Join(t.TempDir(), "missing")))
}

func TestDBPathFromInclude(t *testing.T) {
	dir := t.TempDir()

	included := filepath.Join(dir, "dbpath.conf")
	require.NoError(t, os.WriteFile(included, []byte("DBPath = /included/db\n"), 0o644))

	confPath := filepath.Join(dir, "pacman.conf")
	require.NoError(t, os.WriteFile(confPath,
		[]byte("[options]\nInclude = "+included+"\n"), 0o644))

	require.Equal(t, "/included/db", dbPath(confPath))
}

func TestDBPathFromIncludeGlob(t *testing.T) {
	dir := t.TempDir()
	confDir := filepath.Join(dir, "conf.d")
	require.NoError(t, os.MkdirAll(confDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "10-base.conf"),
		[]byte("DBPath = /first\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "20-override.conf"),
		[]byte("DBPath = /second\n"), 0o644))

	confPath := filepath.Join(dir, "pacman.conf")
	require.NoError(t, os.WriteFile(confPath,
		[]byte("[options]\nInclude = "+filepath.Join(confDir, "*.conf")+"\n"), 0o644))

	require.Equal(t, "/second", dbPath(confPath), "the last glob match wins, like pacman")
}

func TestDBPathSkipsUnreadableInclude(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a 0000 file")
	}

	dir := t.TempDir()
	unreadable := filepath.Join(dir, "unreadable.conf")
	require.NoError(t, os.WriteFile(unreadable, nil, 0o644))
	require.NoError(t, os.Chmod(unreadable, 0))

	confPath := filepath.Join(dir, "pacman.conf")
	require.NoError(t, os.WriteFile(confPath,
		[]byte("[options]\nDBPath = /custom/db\nInclude = "+unreadable+"\n"), 0o644))

	require.Equal(t, "/custom/db", dbPath(confPath))
}
