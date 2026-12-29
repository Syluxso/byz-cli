//go:build unix

package envfile

import (
	"os"
	"syscall"
)

// sameOwner gives path the owner and group of like. A non-root caller
// cannot chown to another user; that is fine when the owner is already
// the caller, and an error otherwise.
func sameOwner(path string, like os.FileInfo) error {
	st, ok := like.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	cur, err := os.Stat(path)
	if err == nil {
		if c, ok := cur.Sys().(*syscall.Stat_t); ok && c.Uid == st.Uid && c.Gid == st.Gid {
			return nil
		}
	}
	return os.Chown(path, int(st.Uid), int(st.Gid))
}
