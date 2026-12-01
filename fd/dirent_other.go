//go:build !linux

package fd

import (
	"io/fs"
	"os"
)

// readEntries calls fn for every entry in dir.
func readEntries(dir string, fn func(name string, kind entryKind)) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		kind := kindOther
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			kind = kindLink
		case entry.IsDir():
			kind = kindDir
		}
		fn(entry.Name(), kind)
	}

	return nil
}
