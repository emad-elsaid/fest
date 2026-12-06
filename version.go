package fest

import (
	"runtime/debug"
	"strings"
)

// modulePath is this library's import path.
const modulePath = "github.com/emad-elsaid/fest"

// Version returns the fest version the running binary was built against, or "(devel)".
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "(devel)"
	}

	if info.Main.Path == modulePath && isPublishedVersion(info.Main.Version) {
		return info.Main.Version
	}

	for _, dep := range info.Deps {
		if dep.Path == modulePath && isPublishedVersion(dep.Version) {
			return dep.Version
		}
	}

	return "(devel)"
}

// isPublishedVersion reports whether v identifies a real release, not a devel build or a replace pseudo-version.
func isPublishedVersion(v string) bool {
	return v != "" && v != "(devel)" && !strings.HasPrefix(v, "v0.0.0-")
}
