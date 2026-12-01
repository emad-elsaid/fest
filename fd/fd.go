// Package fd implements the subset of fd that fest uses: walking a directory
// tree without following symlinks and returning the absolute paths of every
// symlink, while skipping excluded directories. It replaces the external fd
// binary.
package fd

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Symlinks returns the absolute paths of all symlinks under root. Excludes
// match entry base names or, when they contain a slash, paths relative to root.
// Matching directories are skipped. The walk is concurrent, so the result is
// not sorted.
func Symlinks(root string, excludes []string) ([]string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}

	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}

	w := &walker{
		root:           root,
		rootIsResolved: root == resolved,
		excludes:       newExcluder(excludes),
		sem:            make(chan struct{}, max(2, 2*runtime.GOMAXPROCS(0))),
	}
	w.needRel = w.excludes.needsRel()
	if !w.rootIsResolved {
		w.resolvedPrefix = resolved
		if !strings.HasSuffix(w.resolvedPrefix, string(filepath.Separator)) {
			w.resolvedPrefix += string(filepath.Separator)
		}
	}

	if err := w.walkDirE(resolved, ""); err != nil {
		return nil, err
	}
	w.wg.Wait()

	return w.links, nil
}

// entryKind is the file type the walker cares about.
type entryKind uint8

const (
	kindOther entryKind = iota
	kindDir
	kindLink
)

// walker walks one tree and collects its symlinks.
type walker struct {
	root           string
	resolvedPrefix string
	rootIsResolved bool
	needRel        bool

	excludes *excluder

	sem   chan struct{}
	wg    sync.WaitGroup
	mu    sync.Mutex
	links []string
}

// walkDirE walks dir, returning read errors to the caller.
func (w *walker) walkDirE(dir, rel string) error {
	return readEntries(dir, func(name string, kind entryKind) {
		w.handle(dir, rel, name, kind)
	})
}

// walkDir walks dir, skipping unreadable subdirectories.
func (w *walker) walkDir(dir, rel string) { _ = w.walkDirE(dir, rel) }

// handle dispatches one directory entry.
func (w *walker) handle(dir, rel, name string, kind entryKind) {
	if w.excludes.matchName(name) {
		return
	}

	switch kind {
	case kindDir:
		childRel := w.childRel(rel, name)
		if w.excludes.matchRel(childRel) {
			return
		}
		child := filepath.Join(dir, name)
		if w.trySpawn(child, childRel) {
			return
		}
		w.walkDir(child, childRel)
	case kindLink:
		if w.needRel {
			child := name
			if rel != "" {
				child = rel + "/" + name
			}
			if w.excludes.matchRel(child) {
				return
			}
		}
		w.addLink(dir, name)
	}
}

// childRel returns name relative to the walk root when needed.
func (w *walker) childRel(rel, name string) string {
	if !w.needRel {
		return ""
	}
	if rel == "" {
		return strings.Clone(name)
	}
	return rel + "/" + name
}

// trySpawn walks dir in a new goroutine when a worker slot is available.
func (w *walker) trySpawn(dir, rel string) bool {
	select {
	case w.sem <- struct{}{}:
		w.wg.Go(func() {
			defer func() { <-w.sem }()
			w.walkDir(dir, rel)
		})
		return true
	default:
		return false
	}
}

// addLink records the symlink dir/name under the caller's original root.
func (w *walker) addLink(dir, name string) {
	link := filepath.Join(dir, name)
	if !w.rootIsResolved {
		rel := strings.TrimPrefix(link, w.resolvedPrefix)
		link = filepath.Join(w.root, rel)
	}

	w.mu.Lock()
	w.links = append(w.links, link)
	w.mu.Unlock()
}

// excluder holds compiled exclusion patterns.
type excluder struct {
	names     map[string]struct{}
	nameGlobs []string
	paths     []pathPattern
}

type pathPattern struct {
	pattern string
	suffix  string
	glob    bool
}

// newExcluder compiles patterns into base-name and root-relative matchers.
func newExcluder(patterns []string) *excluder {
	e := &excluder{}

	for _, pattern := range patterns {
		pattern = filepath.ToSlash(pattern)

		if strings.Contains(pattern, "/") {
			e.paths = append(e.paths, pathPattern{
				pattern: pattern,
				suffix:  "/" + pattern,
				glob:    hasMeta(pattern),
			})
			continue
		}

		if hasMeta(pattern) {
			e.nameGlobs = append(e.nameGlobs, pattern)
			continue
		}

		if e.names == nil {
			e.names = make(map[string]struct{})
		}
		e.names[pattern] = struct{}{}
	}

	return e
}

// hasMeta reports whether pattern contains glob metacharacters.
func hasMeta(pattern string) bool {
	return strings.ContainsAny(pattern, `*?[\`)
}

// needsRel reports whether matching requires the path relative to the root.
func (e *excluder) needsRel() bool { return len(e.paths) > 0 }

// matchName reports whether a base name is excluded.
func (e *excluder) matchName(name string) bool {
	if e.names != nil {
		if _, ok := e.names[name]; ok {
			return true
		}
	}

	for _, pattern := range e.nameGlobs {
		if matched, err := path.Match(pattern, name); err == nil && matched {
			return true
		}
	}

	return false
}

// matchRel reports whether a root-relative path is excluded.
func (e *excluder) matchRel(rel string) bool {
	for _, p := range e.paths {
		if !p.glob {
			if rel == p.pattern || strings.HasSuffix(rel, p.suffix) {
				return true
			}
			continue
		}

		if matched, err := path.Match(p.pattern, rel); err == nil && matched {
			return true
		}
		if strings.HasSuffix(rel, p.suffix) {
			return true
		}
	}

	return false
}
