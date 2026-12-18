//go:build windows

package safewrite

import (
	"errors"
	"os"
)

// replaceFile fails closed on Windows. The standard library does not expose
// directory-relative handles, ownership changes, or POSIX permission bits,
// so the safe replacement contract cannot be met.
func replaceFile(path string, original, replacement []byte, info os.FileInfo) (Status, error) {
	return StatusUnchanged, &Error{
		Op:   "replace",
		Path: path,
		Kind: ErrPlatformUnsupported,
		Err:  errors.New("directory-relative atomic replacement is unavailable"),
	}
}
