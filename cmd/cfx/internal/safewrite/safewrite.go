// Package safewrite replaces configuration files in place without ever
// leaving the target truncated or partially written.
//
// ReplaceFile validates the target, captures its metadata, verifies that the
// contents and identity still match the caller's original bytes, writes the
// replacement to a temporary file in the same directory, applies the target's
// metadata to it, and atomically renames it over the target. Any failure
// before the rename leaves the target untouched and removes the temporary
// file.
//
// # Metadata policy
//
// The replacement receives the original file's metadata:
//
//   - Ownership: the original uid and gid are preserved. When the calling
//     process cannot set them (it is neither root nor able to use the
//     original values), the replacement is rejected with
//     ErrOwnershipUnsupported before the target is modified.
//   - Permissions: the original permission bits, including setuid, setgid,
//     and sticky, are applied to the temporary file before the rename. The
//     temporary file is created with mode 0600, so it is never more
//     permissive than the original while it exists.
//   - Times: access and modification times are preserved on platforms that
//     expose them. On Linux they are restored with microsecond resolution,
//     the precision of the available futimes call, so sub-microsecond
//     nanoseconds are rounded. Reading the original during verification can
//     update the original's access time as a side effect.
//   - Hard links: a target with more than one link is rejected with
//     ErrHardLinked because an atomic rename would detach the other names
//     from the replaced inode.
//   - Extended attributes and ACLs: on Linux, any extended attribute (which
//     includes POSIX ACLs, security labels, and file capabilities) causes
//     rejection with ErrMetadataUnsupported because the standard library
//     cannot copy it. The check is path based and runs before the final
//     identity check, so an attribute added in that window is not detected.
//
// # Symlinks and directory handling
//
// The target itself must be a regular file and is never followed: it is
// validated with Lstat and opened with O_NOFOLLOW. The parent directory path
// may contain symlinks. It is resolved once when opened, every operation then
// uses that directory handle, and immediately before the rename the path is
// resolved again and compared with the handle; an identity change is
// rejected with ErrParentChanged.
//
// # Platform support
//
// Full support is implemented on Linux using the directory-relative openat,
// renameat, unlinkat, fchown, fchmod, futimes, and fsync calls exposed by
// the standard library. Windows and other operating systems return
// ErrPlatformUnsupported because the standard library does not expose the
// required directory-relative primitives and metadata operations uniformly.
// On those platforms the target is still validated before the error is
// returned.
//
// # Limitations
//
// The final verification and the rename cannot be made one atomic
// compare-and-swap with the standard library, so a modification in that
// narrow window is not detected. The replacement is a new inode: processes
// holding the old file open keep the old contents, and the inode number
// changes. Sparse files are not preserved because the replacement is written
// sequentially. Extended attribute detection depends on the filesystem
// reporting attributes through listxattr. The process must be able to read
// the target because verification compares its contents.
package safewrite

import (
	"bytes"
	"errors"
	"os"
)

// Status reports the outcome of ReplaceFile.
type Status int

const (
	// StatusUnchanged: the target was not replaced.
	StatusUnchanged Status = iota
	// StatusReplaced: replacement committed and durability steps succeeded.
	StatusReplaced
	// StatusReplacedDurabilityUncertain: replacement committed but a later durability step failed.
	StatusReplacedDurabilityUncertain
)

// ErrUnchanged is returned with StatusUnchanged when replacement equals original.
var ErrUnchanged = errors.New("file is unchanged")

// Sentinels classify ReplaceFile failures for errors.Is.
var (
	ErrEmptyPath            = errors.New("path is empty")
	ErrSymlink              = errors.New("target is a symbolic link")
	ErrNotRegular           = errors.New("target is not a regular file")
	ErrHardLinked           = errors.New("target has multiple hard links")
	ErrMetadataUnsupported  = errors.New("target metadata cannot be preserved")
	ErrOwnershipUnsupported = errors.New("target ownership cannot be preserved")
	ErrChanged              = errors.New("target changed since it was read")
	ErrParentChanged        = errors.New("parent directory changed since it was opened")
	ErrTempFile             = errors.New("temporary file operation failed")
	ErrReplacement          = errors.New("replacement failed")
	ErrDurability           = errors.New("directory durability sync failed")
	ErrPlatformUnsupported  = errors.New("atomic replacement is unavailable on this platform")
)

// Error reports a safe replacement failure. It carries only the operation,
// the path, a classifying sentinel, and an optional cause; it never contains
// file contents.
type Error struct {
	Op   string // operation, such as "open", "verify", or "rename"
	Path string // target or directory path
	Kind error  // classifying sentinel, optional
	Err  error  // underlying cause, optional
}

func (e *Error) Error() string {
	message := "safewrite: " + e.Op
	if e.Path != "" {
		message += " " + e.Path
	}
	if e.Kind != nil {
		message += ": " + e.Kind.Error()
	}
	if e.Err != nil {
		message += ": " + e.Err.Error()
	}
	return message
}

// Unwrap exposes the sentinel and the cause to errors.Is and errors.As.
func (e *Error) Unwrap() []error {
	errs := make([]error, 0, 2)
	if e.Kind != nil {
		errs = append(errs, e.Kind)
	}
	if e.Err != nil {
		errs = append(errs, e.Err)
	}
	return errs
}

// The hooks below are seams for in-package tests to simulate a failed commit
// or a failed durability sync. Production builds leave them nil.
var (
	testBeforeRename func() error
	testAfterRename  func() error
)

// ReplaceFile atomically replaces the regular file at path with replacement,
// after verifying the file still has the identity and contents recorded in original.
//
// When original and replacement are equal it returns (StatusUnchanged,
// ErrUnchanged) without touching the filesystem.
func ReplaceFile(path string, original, replacement []byte) (Status, error) {
	if bytes.Equal(original, replacement) {
		return StatusUnchanged, ErrUnchanged
	}
	if path == "" {
		return StatusUnchanged, &Error{Op: "replace", Kind: ErrEmptyPath}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return StatusUnchanged, &Error{Op: "stat", Path: path, Err: err}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return StatusUnchanged, &Error{Op: "replace", Path: path, Kind: ErrSymlink}
	}
	if !info.Mode().IsRegular() {
		return StatusUnchanged, &Error{Op: "replace", Path: path, Kind: ErrNotRegular}
	}
	return replaceFile(path, original, replacement, info)
}
