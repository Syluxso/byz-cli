//go:build !unix

package envfile

import "os"

// sameOwner is a no-op where files have no unix owner.
func sameOwner(string, os.FileInfo) error { return nil }
