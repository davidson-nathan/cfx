//go:build !linux && !windows

package safewrite

import (
	"errors"
	"os"
)

// replaceFile fails closed on platforms without the directory-relative
// primitives and metadata calls that the safe replacement contract requires.
func replaceFile(path string, original, replacement []byte, info os.FileInfo) (Status, error) {
	return StatusUnchanged, &Error{
		Op:   "replace",
		Path: path,
		Kind: ErrPlatformUnsupported,
		Err:  errors.New("directory-relative atomic replacement is unavailable"),
	}
}
