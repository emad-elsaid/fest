//go:build linux

package fd

import (
	"errors"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// errMalformedDirent reports a dirent record that does not fit the buffer.
var errMalformedDirent = errors.New("malformed dirent")

// direntBufPool reuses read buffers across directory walks.
var direntBufPool = sync.Pool{New: func() any {
	b := make([]byte, 32*1024)
	return &b
}}

// readEntries calls fn for every entry; name is valid only during the call.
func readEntries(dir string, fn func(name string, kind entryKind)) error {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()

	bufp := direntBufPool.Get().(*[]byte)
	buf := *bufp
	defer direntBufPool.Put(bufp)

	for {
		n, err := unix.ReadDirent(fd, buf)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if n <= 0 {
			return nil
		}

		for b := buf[:n]; len(b) > 0; {
			d := (*unix.Dirent)(unsafe.Pointer(&b[0]))
			if d.Reclen == 0 || int(d.Reclen) > len(b) {
				return errMalformedDirent
			}

			name := direntName(d)
			if name != "." && name != ".." {
				fn(name, direntKind(fd, d.Type, name))
			}

			b = b[d.Reclen:]
		}
	}
}

// direntName extracts the NUL-terminated name from a dirent record.
func direntName(d *unix.Dirent) string {
	off := int(unsafe.Offsetof(d.Name))
	length := int(d.Reclen) - off
	if length <= 0 {
		return ""
	}

	name := unsafe.String((*byte)(unsafe.Pointer(&d.Name[0])), length)
	if i := strings.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	return name
}

// direntKind maps a d_type to an entryKind, falling back to fstatat.
func direntKind(fd int, typ uint8, name string) entryKind {
	switch typ {
	case unix.DT_DIR:
		return kindDir
	case unix.DT_LNK:
		return kindLink
	case unix.DT_UNKNOWN:
		var st unix.Stat_t
		if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
			switch st.Mode & unix.S_IFMT {
			case unix.S_IFDIR:
				return kindDir
			case unix.S_IFLNK:
				return kindLink
			}
		}
	}

	return kindOther
}
