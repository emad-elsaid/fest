package fest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const samplePacmanConf = `[options]
HoldPkg = pacman glibc
# a comment that must survive
Architecture = auto

[core]
Server = https://example.com/core
`

func TestSetIgnorePkgLine(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		pkgs     []string
		expected string
	}{
		{
			name: "insert after [options] when no IgnorePkg exists",
			text: samplePacmanConf,
			pkgs: []string{"linux", "docker"},
			expected: `[options]
IgnorePkg = linux docker
HoldPkg = pacman glibc
# a comment that must survive
Architecture = auto

[core]
Server = https://example.com/core
`,
		},
		{
			name: "replace first and consolidate later IgnorePkg lines",
			text: `[options]
IgnorePkg = linux
HoldPkg = pacman
IgnorePkg = docker

[core]
`,
			pkgs: []string{"linux", "docker"},
			expected: `[options]
IgnorePkg = linux docker
HoldPkg = pacman

[core]
`,
		},
		{
			name: "empty declaration removes all IgnorePkg lines",
			text: `[options]
IgnorePkg = linux
HoldPkg = pacman

[core]
`,
			pkgs: nil,
			expected: `[options]
HoldPkg = pacman

[core]
`,
		},
		{
			name:     "no change needed with no declaration",
			text:     samplePacmanConf,
			pkgs:     nil,
			expected: samplePacmanConf,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := setIgnorePkgLine(tc.text, tc.pkgs)
			require.NoError(t, err)
			require.Equal(t, tc.expected, got)
		})
	}
}

func TestSetIgnorePkgLineNoOptionsSection(t *testing.T) {
	_, err := setIgnorePkgLine("[core]\nServer = x\n", []string{"linux"})
	require.ErrorContains(t, err, "no [options] section")
}

// Commented IgnorePkg lines must never be touched.
func TestSetIgnorePkgLineIgnoresComments(t *testing.T) {
	got, err := setIgnorePkgLine("[options]\n#IgnorePkg = linux\n", []string{"docker"})
	require.NoError(t, err)
	require.Equal(t, "[options]\nIgnorePkg = docker\n#IgnorePkg = linux\n", got)
}

func TestValidateIgnorePkg(t *testing.T) {
	require.NoError(t, validateIgnorePkg("[options]\nIgnorePkg = linux docker\n", []string{"linux", "docker"}))
	require.ErrorContains(t, validateIgnorePkg("[options]\nIgnorePkg = linux\n", []string{"docker"}), "does not match")
}

func TestPacmanIgnoreListInstalled(t *testing.T) {
	original := pacmanConfPath
	pacmanConfPath = filepath.Join(t.TempDir(), "pacman.conf")
	t.Cleanup(func() { pacmanConfPath = original })

	require.NoError(t, os.WriteFile(pacmanConfPath,
		[]byte("[options]\nIgnorePkg = linux docker\n"), 0644))

	installed, err := pacmanIgnore{}.ListInstalled()
	require.NoError(t, err)
	require.Equal(t, []string{"linux", "docker"}, installed)
}

// Install must back up the config and converge its IgnorePkg to the declaration.
func TestPacmanIgnoreInstall(t *testing.T) {
	original := pacmanConfPath
	pacmanConfPath = filepath.Join(t.TempDir(), "pacman.conf")
	t.Cleanup(func() { pacmanConfPath = original })

	originalWanted := wantedIgnoredPackages
	wantedIgnoredPackages = []string{"linux"}
	t.Cleanup(func() { wantedIgnoredPackages = originalWanted })

	require.NoError(t, os.WriteFile(pacmanConfPath,
		[]byte("[options]\nIgnorePkg = stale\nHoldPkg = pacman\n\n[core]\n"), 0644))

	fakeSudo(t)

	require.NoError(t, pacmanIgnore{}.Install([]string{"linux"}))

	content, err := os.ReadFile(pacmanConfPath)
	require.NoError(t, err)
	require.Equal(t, "[options]\nIgnorePkg = linux\nHoldPkg = pacman\n\n[core]\n", string(content))

	_, err = os.Stat(pacmanConfPath + ".fest.bak")
	require.NoError(t, err, "a backup must be written before touching pacman.conf")
}

// Without any IgnorePackage declaration, update must leave hand-written pins alone.
func TestPacmanIgnoreUpdateNoDeclarations(t *testing.T) {
	originalPath := pacmanConfPath
	pacmanConfPath = filepath.Join(t.TempDir(), "pacman.conf")
	t.Cleanup(func() { pacmanConfPath = originalPath })

	originalWanted := wantedIgnoredPackages
	wantedIgnoredPackages = nil
	t.Cleanup(func() { wantedIgnoredPackages = originalWanted })

	conf := "[options]\nIgnorePkg = linux\n"
	require.NoError(t, os.WriteFile(pacmanConfPath, []byte(conf), 0644))

	require.NoError(t, pacmanIgnore{}.Update())

	content, err := os.ReadFile(pacmanConfPath)
	require.NoError(t, err)
	require.Equal(t, conf, string(content), "a manual pin must survive an undeclared update")

	_, err = os.Stat(pacmanConfPath + ".fest.bak")
	require.ErrorIs(t, err, os.ErrNotExist, "nothing to do means no backup churn")
}

// IgnorePkg entries supplied via Include are invisible on purpose: fest only
// manages what it can edit.
func TestPacmanIgnoreListInstalledIgnoresIncludes(t *testing.T) {
	dir := t.TempDir()
	original := pacmanConfPath
	pacmanConfPath = filepath.Join(dir, "pacman.conf")
	t.Cleanup(func() { pacmanConfPath = original })

	require.NoError(t, os.WriteFile(filepath.Join(dir, "inc.conf"),
		[]byte("[options]\nIgnorePkg = hidden\n"), 0644))
	require.NoError(t, os.WriteFile(pacmanConfPath,
		[]byte("[options]\nInclude = "+filepath.Join(dir, "inc.conf")+"\nIgnorePkg = visible\n"), 0644))

	installed, err := pacmanIgnore{}.ListInstalled()
	require.NoError(t, err)
	require.Equal(t, []string{"visible"}, installed)
}

// A package name containing whitespace would corrupt the consolidated line.
func TestIgnorePackageValidation(t *testing.T) {
	original := wantedIgnoredPackages
	wantedIgnoredPackages = nil
	t.Cleanup(func() { wantedIgnoredPackages = original })

	IgnorePackage("linux docker")
	require.Empty(t, wantedIgnoredPackages, "whitespace inside a name is rejected")

	IgnorePackage("  linux  ")
	require.Equal(t, []string{"linux"}, wantedIgnoredPackages, "surrounding whitespace is trimmed")
}

// Only the first [options] section gets the consolidated line, even though
// duplicate sections are invalid config that must not crash fest.
func TestSetIgnorePkgLineMultipleOptionsSections(t *testing.T) {
	got, err := setIgnorePkgLine("[core]\nServer = x\n\n[options]\nHoldPkg = pacman\n\n[options]\nArchitecture = auto\n", []string{"linux"})
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(got, "IgnorePkg = linux"))
}

func TestSetIgnorePkgLineEdgeCases(t *testing.T) {
	t.Run("no trailing newline", func(t *testing.T) {
		got, err := setIgnorePkgLine("[options]\nHoldPkg = pacman", []string{"linux"})
		require.NoError(t, err)
		require.Equal(t, "[options]\nIgnorePkg = linux\nHoldPkg = pacman", got)
	})

	t.Run("options not the first section", func(t *testing.T) {
		got, err := setIgnorePkgLine("[core]\nServer = x\n\n[options]\n", []string{"linux"})
		require.NoError(t, err)
		require.Equal(t, "[core]\nServer = x\n\n[options]\nIgnorePkg = linux\n", got)
	})
}

func TestPacmanIgnoreUninstallPreview(t *testing.T) {
	preview := pacmanIgnore{}.UninstallPreview([]string{"linux"})
	require.Equal(t, "remove pin from pacman.conf", preview["linux"])
}
