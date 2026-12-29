//go:build linux

package safewrite

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

// targetSnapshot is the identity and metadata that must still describe the
// target at commit time.
type targetSnapshot struct {
	dev   uint64
	ino   uint64
	nlink uint64
	mode  uint32
	uid   uint32
	gid   uint32
	size  int64
	atime syscall.Timespec
	mtime syscall.Timespec
	ctime syscall.Timespec
}

func snapshotOf(stat *syscall.Stat_t) targetSnapshot {
	return targetSnapshot{
		dev:   uint64(stat.Dev),
		ino:   uint64(stat.Ino),
		nlink: uint64(stat.Nlink),
		mode:  uint32(stat.Mode),
		uid:   uint32(stat.Uid),
		gid:   uint32(stat.Gid),
		size:  int64(stat.Size),
		atime: stat.Atim,
		mtime: stat.Mtim,
		ctime: stat.Ctim,
	}
}

// sameIdentity reports whether two observations describe the same file state.
// Permission bits, ownership, and ctime are included so a concurrent chmod or
// chown is detected instead of being reverted by the rename.
func (s targetSnapshot) sameIdentity(other targetSnapshot) bool {
	return s.dev == other.dev &&
		s.ino == other.ino &&
		s.size == other.size &&
		s.nlink == other.nlink &&
		s.mode == other.mode &&
		s.uid == other.uid &&
		s.gid == other.gid &&
		s.mtime == other.mtime &&
		s.ctime == other.ctime
}

func replaceFile(path string, original, replacement []byte, info os.FileInfo) (Status, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return StatusUnchanged, &Error{Op: "stat", Path: path, Kind: ErrMetadataUnsupported}
	}
	want := snapshotOf(stat)

	directory, name, err := splitPath(path)
	if err != nil {
		return StatusUnchanged, err
	}

	dir, err := os.OpenFile(directory, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return StatusUnchanged, &Error{Op: "open", Path: directory, Err: err}
	}
	defer func() { _ = dir.Close() }()
	dirfd := int(dir.Fd())

	if err := verifyDirectory(dirfd, directory); err != nil {
		return StatusUnchanged, err
	}

	// Verify the target through the directory handle before deciding whether
	// its metadata can be preserved.
	contents, observed, err := readTarget(dirfd, name, path, len(original))
	if err != nil {
		return StatusUnchanged, err
	}
	if !want.sameIdentity(observed) || !bytes.Equal(contents, original) {
		return StatusUnchanged, &Error{Op: "verify", Path: path, Kind: ErrChanged}
	}

	if want.nlink > 1 {
		return StatusUnchanged, &Error{Op: "replace", Path: path, Kind: ErrHardLinked}
	}
	if err := rejectExtendedAttributes(path); err != nil {
		return StatusUnchanged, err
	}
	if !ownershipPreservable(want.uid, want.gid) {
		return StatusUnchanged, &Error{Op: "replace", Path: path, Kind: ErrOwnershipUnsupported}
	}

	tempName, temp, err := createTemporary(dirfd)
	if err != nil {
		return StatusUnchanged, &Error{Op: "create", Path: path, Kind: ErrTempFile, Err: err}
	}
	committed := false
	defer func() {
		if !committed {
			_ = temp.Close()
			_ = syscall.Unlinkat(dirfd, tempName)
		}
	}()

	applied, err := prepareTemporary(temp, path, replacement, want)
	if err != nil {
		return StatusUnchanged, err
	}
	if err := verifyTemporary(dirfd, tempName, path, applied); err != nil {
		return StatusUnchanged, err
	}

	// Final verification immediately before the commit.
	if err := verifyDirectory(dirfd, directory); err != nil {
		return StatusUnchanged, err
	}
	finalContents, finalObserved, err := readTarget(dirfd, name, path, len(original))
	if err != nil {
		return StatusUnchanged, err
	}
	if !want.sameIdentity(finalObserved) || !bytes.Equal(finalContents, original) {
		return StatusUnchanged, &Error{Op: "verify", Path: path, Kind: ErrChanged}
	}

	if testBeforeRename != nil {
		if err := testBeforeRename(); err != nil {
			return StatusUnchanged, &Error{Op: "rename", Path: path, Kind: ErrReplacement, Err: err}
		}
	}
	if err := syscall.Renameat(dirfd, tempName, dirfd, name); err != nil {
		return StatusUnchanged, &Error{Op: "rename", Path: path, Kind: ErrReplacement, Err: err}
	}
	committed = true

	if testAfterRename != nil {
		if err := testAfterRename(); err != nil {
			return StatusReplacedDurabilityUncertain, &Error{Op: "sync", Path: path, Kind: ErrDurability, Err: err}
		}
	}
	if err := syscall.Fsync(dirfd); err != nil {
		return StatusReplacedDurabilityUncertain, &Error{Op: "sync", Path: path, Kind: ErrDurability, Err: err}
	}
	return StatusReplaced, nil
}

// splitPath separates the directory handle from the target name and rejects
// names that cannot refer to a file entry.
func splitPath(path string) (string, string, error) {
	directory := filepath.Dir(path)
	name := filepath.Base(path)
	if name == "." || name == ".." || name == string(filepath.Separator) {
		return "", "", &Error{Op: "replace", Path: path, Kind: ErrNotRegular}
	}
	return directory, name, nil
}

// verifyDirectory confirms that directory still resolves to the directory
// handle that was opened. The handle is authoritative for all operations.
func verifyDirectory(dirfd int, directory string) error {
	var handle syscall.Stat_t
	if err := syscall.Fstat(dirfd, &handle); err != nil {
		return &Error{Op: "stat", Path: directory, Err: err}
	}
	info, err := os.Stat(directory)
	if err != nil {
		return &Error{Op: "stat", Path: directory, Err: err}
	}
	current, ok := info.Sys().(*syscall.Stat_t)
	if !ok || current.Dev != handle.Dev || current.Ino != handle.Ino {
		return &Error{Op: "verify", Path: directory, Kind: ErrParentChanged}
	}
	return nil
}

// readTarget opens the target relative to dirfd without following symlinks,
// observes it, and reads at most one byte beyond the caller's original size.
// O_NONBLOCK keeps a swapped-in FIFO from blocking the open; the regular-file
// check rejects it before any read.
func readTarget(dirfd int, name, path string, originalSize int) ([]byte, targetSnapshot, error) {
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		kind := error(nil)
		if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ESTALE) {
			kind = ErrChanged
		}
		return nil, targetSnapshot{}, &Error{Op: "open", Path: path, Kind: kind, Err: err}
	}
	file := os.NewFile(uintptr(fd), name)
	defer func() { _ = file.Close() }()

	var stat syscall.Stat_t
	if err := syscall.Fstat(fd, &stat); err != nil {
		return nil, targetSnapshot{}, &Error{Op: "stat", Path: path, Err: err}
	}
	if stat.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, targetSnapshot{}, &Error{Op: "open", Path: path, Kind: ErrNotRegular}
	}
	observed := snapshotOf(&stat)

	contents, err := io.ReadAll(io.LimitReader(file, int64(originalSize)+1))
	if err != nil {
		return nil, targetSnapshot{}, &Error{Op: "read", Path: path, Err: err}
	}
	return contents, observed, nil
}

var temporaryCounter uint64

// createTemporary creates a uniquely named file in the target directory with
// the tightest useful mode. O_EXCL guarantees an existing entry, including a
// symlink, is never followed.
func createTemporary(dirfd int) (string, *os.File, error) {
	for attempt := 0; attempt < 100; attempt++ {
		sequence := atomic.AddUint64(&temporaryCounter, 1)
		name := ".safewrite-" + strconv.Itoa(os.Getpid()) + "-" +
			strconv.FormatUint(sequence, 10) + "-" +
			strconv.FormatInt(time.Now().UnixNano(), 36)
		fd, err := syscall.Openat(dirfd, name,
			syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_CLOEXEC, 0o600)
		if err == nil {
			return name, os.NewFile(uintptr(fd), name), nil
		}
		if !errors.Is(err, syscall.EEXIST) {
			return "", nil, err
		}
	}
	return "", nil, errors.New("no unique temporary name available")
}

// prepareTemporary writes the replacement, applies the target metadata, and
// flushes the result. Ownership is applied before permissions because changing
// ownership clears setuid and setgid on Linux.
func prepareTemporary(temp *os.File, target string, replacement []byte, want targetSnapshot) (syscall.Stat_t, error) {
	var applied syscall.Stat_t
	fd := int(temp.Fd())
	written, err := temp.Write(replacement)
	if err != nil {
		return applied, &Error{Op: "write", Path: target, Kind: ErrTempFile, Err: err}
	}
	if written != len(replacement) {
		return applied, &Error{Op: "write", Path: target, Kind: ErrTempFile, Err: io.ErrShortWrite}
	}
	if err := syscall.Fchown(fd, int(want.uid), int(want.gid)); err != nil {
		kind := error(ErrTempFile)
		if errors.Is(err, syscall.EPERM) {
			kind = ErrOwnershipUnsupported
		}
		return applied, &Error{Op: "chown", Path: target, Kind: kind, Err: err}
	}
	if err := syscall.Fchmod(fd, want.mode&0o7777); err != nil {
		return applied, &Error{Op: "chmod", Path: target, Kind: ErrTempFile, Err: err}
	}
	// Update times through the descriptor instead of resolving the temporary
	// name again for a mutating operation.
	if err := syscall.Futimes(fd, timevals(want.atime, want.mtime)); err != nil {
		return applied, &Error{Op: "utimes", Path: target, Kind: ErrMetadataUnsupported, Err: err}
	}
	if err := syscall.Fstat(fd, &applied); err != nil {
		return applied, &Error{Op: "stat", Path: target, Kind: ErrTempFile, Err: err}
	}
	if applied.Uid != want.uid || applied.Gid != want.gid || applied.Mode&0o7777 != want.mode&0o7777 {
		return applied, &Error{Op: "metadata", Path: target, Kind: ErrMetadataUnsupported}
	}
	if err := temp.Sync(); err != nil {
		return applied, &Error{Op: "sync", Path: target, Kind: ErrTempFile, Err: err}
	}
	if err := temp.Close(); err != nil {
		return applied, &Error{Op: "close", Path: target, Kind: ErrTempFile, Err: err}
	}
	return applied, nil
}

// oPath is the Linux O_PATH flag. Package syscall does not define it on every
// architecture, but the value is the same everywhere. O_PATH opens a name
// without requiring read permission, which matters because the temporary file
// already carries the target's final mode.
const oPath = 0x200000

// verifyTemporary confirms the temporary name still refers to the inode that
// was written and flushed before it is renamed into place. The name is opened
// relative to dirfd so no joined path is resolved.
func verifyTemporary(dirfd int, tempName, target string, want syscall.Stat_t) error {
	fd, err := syscall.Openat(dirfd, tempName, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return &Error{Op: "verify", Path: target, Kind: ErrTempFile, Err: err}
	}
	defer func() { _ = syscall.Close(fd) }()
	var current syscall.Stat_t
	if err := syscall.Fstat(fd, &current); err != nil {
		return &Error{Op: "verify", Path: target, Kind: ErrTempFile, Err: err}
	}
	if current.Dev != want.Dev || current.Ino != want.Ino {
		return &Error{Op: "verify", Path: target, Kind: ErrChanged}
	}
	return nil
}

func timevals(atime, mtime syscall.Timespec) []syscall.Timeval {
	return []syscall.Timeval{
		syscall.NsecToTimeval(timespecNanos(atime)),
		syscall.NsecToTimeval(timespecNanos(mtime)),
	}
}

func timespecNanos(ts syscall.Timespec) int64 {
	return int64(ts.Sec)*1e9 + int64(ts.Nsec)
}

// rejectExtendedAttributes fails closed when the target carries attributes
// that cannot be copied, such as POSIX ACLs, security labels, or capabilities.
func rejectExtendedAttributes(path string) error {
	size, err := syscall.Listxattr(path, nil)
	if err != nil {
		if errors.Is(err, syscall.ENOTSUP) {
			return nil
		}
		return &Error{Op: "listxattr", Path: path, Kind: ErrMetadataUnsupported, Err: err}
	}
	if size > 0 {
		return &Error{Op: "listxattr", Path: path, Kind: ErrMetadataUnsupported,
			Err: errors.New("extended attributes or ACLs are present")}
	}
	return nil
}

// ownershipPreservable reports whether the process can apply uid and gid to a
// file it owns. Root can set anything; otherwise the uid must match and the
// gid must be the effective group or a supplementary group.
func ownershipPreservable(uid, gid uint32) bool {
	if os.Geteuid() == 0 {
		return true
	}
	if uid != uint32(os.Geteuid()) {
		return false
	}
	if gid == uint32(os.Getegid()) {
		return true
	}
	groups, err := os.Getgroups()
	if err != nil {
		return false
	}
	for _, group := range groups {
		if uint32(group) == gid {
			return true
		}
	}
	return false
}
