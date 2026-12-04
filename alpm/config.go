package alpm

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	pacmanconf "github.com/Morganamilo/go-pacmanconf"
)

// DefaultDBPath is the default location of pacman's database on Arch Linux.
const DefaultDBPath = "/var/lib/pacman"

// DefaultConfigPath is pacman's default configuration file.
const DefaultConfigPath = "/etc/pacman.conf"

// ConfiguredDBPath returns the database path configured in the system's
// pacman.conf, falling back to DefaultDBPath.
func ConfiguredDBPath() string {
	return dbPath(DefaultConfigPath)
}

// dbPath returns the database path configured in the given pacman.conf, falling
// back to DefaultDBPath when the file cannot be read or does not set DBPath.
func dbPath(confPath string) string {
	conf, err := LoadConfig(confPath, "/")
	if err != nil || conf.DBPath == "" {
		return DefaultDBPath
	}

	return conf.DBPath
}

// LoadConfig parses pacman.conf at confPath for root, expanding Include
// directives and applying the defaults pacman itself would report. It replaces
// the pacman-conf binary.
func LoadConfig(confPath, root string) (*pacmanconf.Config, error) {
	text, err := readConfig(confPath, 0)
	if err != nil {
		return nil, err
	}

	conf, err := pacmanconf.Parse(text)
	if err != nil {
		return nil, err
	}

	applyDefaults(conf, root)

	return conf, nil
}

// Default paths compiled into pacman.
const (
	defaultRootDir  = "/"
	defaultCacheDir = "/var/cache/pacman/pkg/"
	defaultHookDir  = "/etc/pacman.d/hooks/"
	defaultGPGDir   = "/etc/pacman.d/gnupg/"
	defaultLogFile  = "/var/log/pacman.log"
)

// applyDefaults fills the values pacman computes when an option is absent.
func applyDefaults(conf *pacmanconf.Config, root string) {
	if root == "" {
		root = defaultRootDir
	}

	conf.RootDir = root

	// pacman.conf lists these options space-separated; the INI parser keeps
	// each line whole.
	for _, values := range []*[]string{
		&conf.CacheDir, &conf.HookDir, &conf.HoldPkg, &conf.IgnorePkg,
		&conf.IgnoreGroup, &conf.Architecture, &conf.NoUpgrade,
		&conf.NoExtract, &conf.CleanMethod, &conf.SigLevel,
		&conf.LocalFileSigLevel, &conf.RemoteFileSigLevel,
	} {
		*values = splitFields(*values)
	}

	for i := range conf.Repos {
		conf.Repos[i].Usage = splitFields(conf.Repos[i].Usage)
		conf.Repos[i].SigLevel = splitFields(conf.Repos[i].SigLevel)
	}

	if conf.DBPath == "" {
		conf.DBPath = rooted(root, DefaultDBPath)
	}

	if conf.LogFile == "" {
		conf.LogFile = rooted(root, defaultLogFile)
	}

	if len(conf.CacheDir) == 0 {
		conf.CacheDir = []string{defaultCacheDir}
	}

	if len(conf.HookDir) == 0 {
		conf.HookDir = []string{defaultHookDir}
	}

	if conf.GPGDir == "" {
		conf.GPGDir = defaultGPGDir
	}

	if len(conf.CleanMethod) == 0 {
		conf.CleanMethod = []string{"KeepInstalled"}
	}

	if len(conf.Architecture) == 0 {
		conf.Architecture = []string{machineArch()}
	}

	for i, arch := range conf.Architecture {
		if arch == "auto" {
			conf.Architecture[i] = machineArch()
		}
	}

	baseSig := defaultSigLevel
	if len(conf.SigLevel) > 0 {
		baseSig = processSigLevel(conf.SigLevel, 0)
	}

	conf.SigLevel = baseSig.strings()

	if len(conf.LocalFileSigLevel) > 0 {
		conf.LocalFileSigLevel = processSigLevel(conf.LocalFileSigLevel, baseSig&sigPackageMask).packageStrings()
	}

	if len(conf.RemoteFileSigLevel) > 0 {
		conf.RemoteFileSigLevel = processSigLevel(conf.RemoteFileSigLevel, baseSig&sigPackageMask).packageStrings()
	}

	for i := range conf.Repos {
		if len(conf.Repos[i].Usage) == 0 {
			conf.Repos[i].Usage = []string{"All"}
		}
	}
}

// rooted prefixes a compiled-in path with root, matching pacman's --root.
func rooted(root, path string) string {
	if root == "" || root == "/" {
		return path
	}

	return filepath.Join(root, path)
}

// splitFields flattens space-separated repeating options.
func splitFields(values []string) []string {
	var out []string

	for _, value := range values {
		out = append(out, strings.Fields(value)...)
	}

	return out
}

// machineArch returns the architecture name pacman reports for "auto".
func machineArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	case "386":
		return "i686"
	default:
		return runtime.GOARCH
	}
}

// sigLevel is a bitmask of the SigLevel flags pacman.conf exposes.
type sigLevel uint

const (
	sigPackage sigLevel = 1 << iota
	sigPackageOptional
	sigPackageMarginalOK
	sigPackageUnknownOK
	sigDatabase
	sigDatabaseOptional
	sigDatabaseMarginalOK
	sigDatabaseUnknownOK

	sigPackageMask = sigPackage | sigPackageOptional | sigPackageMarginalOK | sigPackageUnknownOK
)

// defaultSigLevel is pacman's SigLevel when the option is absent.
const defaultSigLevel sigLevel = sigPackage | sigDatabase

// processSigLevel collapses pacman.conf SigLevel tokens into flags.
func processSigLevel(values []string, level sigLevel) sigLevel {
	for _, original := range values {
		value := original
		packages, databases := true, true

		switch {
		case strings.HasPrefix(original, "Package"):
			value = strings.TrimPrefix(original, "Package")
			databases = false
		case strings.HasPrefix(original, "Database"):
			value = strings.TrimPrefix(original, "Database")
			packages = false
		}

		switch value {
		case "Never":
			if packages {
				level &^= sigPackage
			}
			if databases {
				level &^= sigDatabase
			}
		case "Optional":
			if packages {
				level |= sigPackage | sigPackageOptional
			}
			if databases {
				level |= sigDatabase | sigDatabaseOptional
			}
		case "Required":
			if packages {
				level = level&^sigPackageOptional | sigPackage
			}
			if databases {
				level = level&^sigDatabaseOptional | sigDatabase
			}
		case "TrustedOnly":
			if packages {
				level &^= sigPackageMarginalOK | sigPackageUnknownOK
			}
			if databases {
				level &^= sigDatabaseMarginalOK | sigDatabaseUnknownOK
			}
		case "TrustAll":
			if packages {
				level |= sigPackageMarginalOK | sigPackageUnknownOK
			}
			if databases {
				level |= sigDatabaseMarginalOK | sigDatabaseUnknownOK
			}
		}
	}

	return level
}

// strings renders the level the way pacman-conf prints SigLevel.
func (level sigLevel) strings() []string {
	values := level.packageStrings()

	if level&sigDatabase != 0 {
		if level&sigDatabaseOptional != 0 {
			values = append(values, "DatabaseOptional")
		} else {
			values = append(values, "DatabaseRequired")
		}

		if level&(sigDatabaseMarginalOK|sigDatabaseUnknownOK) != 0 {
			values = append(values, "DatabaseTrustAll")
		} else {
			values = append(values, "DatabaseTrustedOnly")
		}
	} else {
		values = append(values, "DatabaseNever")
	}

	return values
}

// packageStrings renders only the package flags of the level.
func (level sigLevel) packageStrings() []string {
	if level&sigPackage == 0 {
		return []string{"PackageNever"}
	}

	values := []string{"PackageRequired"}
	if level&sigPackageOptional != 0 {
		values[0] = "PackageOptional"
	}

	if level&(sigPackageMarginalOK|sigPackageUnknownOK) != 0 {
		return append(values, "PackageTrustAll")
	}

	return append(values, "PackageTrustedOnly")
}

// maxIncludeDepth bounds recursive Include directives so include cycles cannot
// loop forever.
const maxIncludeDepth = 10

// readConfig reads a pacman.conf and expands Include directives in place, so
// options in included files (and mirrorlists in repository sections) are parsed
// in their original section context.
func readConfig(path string, depth int) (string, error) {
	if depth > maxIncludeDepth {
		return "", fmt.Errorf("too many nested includes: %s", path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	var expanded strings.Builder

	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(line, "\n")

		key, value, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "Include") {
			matches, err := filepath.Glob(strings.TrimSpace(value))
			if err != nil {
				return "", err
			}

			for _, match := range matches {
				included, err := readConfig(match, depth+1)
				if err != nil {
					continue
				}

				expanded.WriteString(included)
				expanded.WriteByte('\n')
			}

			continue
		}

		expanded.WriteString(line)
		expanded.WriteByte('\n')
	}

	return expanded.String(), nil
}
