package alpm

import (
	"path"
	"strings"

	pacmanconf "github.com/Morganamilo/go-pacmanconf"
)

// IgnoreMatcher returns a predicate reporting whether a package should be
// ignored according to the configuration's IgnorePkg and IgnoreGroup globs.
func IgnoreMatcher(conf *pacmanconf.Config) func(name string, groups []string) bool {
	return func(name string, groups []string) bool {
		return matchesAny(conf.IgnorePkg, name) || groupsMatchAny(conf.IgnoreGroup, groups)
	}
}

// matchesAny reports whether name matches any of the glob patterns. pacman
// uses fnmatch(3); path.Match is close enough for package and group names, but
// its negation syntax is [^...] instead of [!...], so translate that.
func matchesAny(patterns []string, name string) bool {
	for _, pattern := range patterns {
		pattern = strings.ReplaceAll(pattern, "[!", "[^")

		if matched, err := path.Match(pattern, name); err == nil && matched {
			return true
		}
	}

	return false
}

// groupsMatchAny reports whether any group matches any of the glob patterns.
func groupsMatchAny(patterns, groups []string) bool {
	for _, group := range groups {
		if matchesAny(patterns, group) {
			return true
		}
	}

	return false
}
