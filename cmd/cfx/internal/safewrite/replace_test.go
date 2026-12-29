//go:build linux

package safewrite

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func writeTarget(t *testing.T, dir, name string, contents []byte, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, contents, mode); err != nil {
		t.Fatalf("write target: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod target: %v", err)
	}
	return path
}

func readContents(t *testing.T, path string) []byte {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	return contents
}

func assertNoTemporaryFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read directory: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".safewrite-") {
			t.Errorf("temporary file %q was not removed", entry.Name())
		}
	}
}

func useBeforeRename(t *testing.T, hook func() error) {
	t.Helper()
	previous := testBeforeRename
	testBeforeRename = hook
	t.Cleanup(func() { testBeforeRename = previous })
}

func useAfterRename(t *testing.T, hook func() error) {
	t.Helper()
	previous := testAfterRename
	testAfterRename = hook
	t.Cleanup(func() { testAfterRename = previous })
}

func TestReplaceFileUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.conf")
	original := []byte("same")
	status, err := ReplaceFile(path, original, append([]byte(nil), original...))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrUnchanged) {
		t.Fatalf("err = %v, want ErrUnchanged", err)
	}
	if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("unchanged replacement touched the filesystem: %v", statErr)
	}
}

func TestReplaceFileEmptyPath(t *testing.T) {
	status, err := ReplaceFile("", []byte("old"), []byte("new"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrEmptyPath) {
		t.Fatalf("err = %v, want ErrEmptyPath", err)
	}
}

func TestReplaceFileRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	link := filepath.Join(dir, "link.conf")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	status, err := ReplaceFile(link, []byte("original"), []byte("replacement"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrSymlink) {
		t.Fatalf("err = %v, want ErrSymlink", err)
	}
	if got := readContents(t, target); !bytes.Equal(got, []byte("original")) {
		t.Fatalf("symlink target changed: %q", got)
	}
}

func TestReplaceFileRejectsDirectory(t *testing.T) {
	dir := t.TempDir()
	status, err := ReplaceFile(dir, []byte("old"), []byte("new"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrNotRegular) {
		t.Fatalf("err = %v, want ErrNotRegular", err)
	}
}

func TestReplaceFileRejectsHardLink(t *testing.T) {
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	if err := os.Link(path, filepath.Join(dir, "other.conf")); err != nil {
		t.Fatalf("create hard link: %v", err)
	}

	status, err := ReplaceFile(path, []byte("original"), []byte("replacement"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrHardLinked) {
		t.Fatalf("err = %v, want ErrHardLinked", err)
	}
	if got := readContents(t, path); !bytes.Equal(got, []byte("original")) {
		t.Fatalf("hard-linked target changed: %q", got)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestReplaceFileRejectsExtendedAttributes(t *testing.T) {
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	if err := syscall.Setxattr(path, "user.safewrite-test", []byte("value"), 0); err != nil {
		t.Skipf("extended attributes unavailable: %v", err)
	}

	status, err := ReplaceFile(path, []byte("original"), []byte("replacement"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrMetadataUnsupported) {
		t.Fatalf("err = %v, want ErrMetadataUnsupported", err)
	}
	if got := readContents(t, path); !bytes.Equal(got, []byte("original")) {
		t.Fatalf("target changed: %q", got)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestReplaceFileReplacesContentAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("old contents"), 0o640)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}

	status, err := ReplaceFile(path, []byte("old contents"), []byte("new contents"))
	if err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	if status != StatusReplaced {
		t.Fatalf("status = %v, want StatusReplaced", status)
	}
	if got := readContents(t, path); !bytes.Equal(got, []byte("new contents")) {
		t.Fatalf("contents = %q, want %q", got, "new contents")
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat replacement: %v", err)
	}
	if after.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, want 0640", after.Mode().Perm())
	}
	wantTime := syscall.TimevalToNsec(syscall.NsecToTimeval(before.ModTime().UnixNano()))
	if got := after.ModTime().UnixNano(); got != wantTime {
		t.Fatalf("mtime = %d, want %d", got, wantTime)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestReplaceFileDetectsConcurrentModification(t *testing.T) {
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	original := []byte("original")
	if err := os.WriteFile(path, []byte("changed concurrently"), 0o644); err != nil {
		t.Fatalf("modify target: %v", err)
	}

	status, err := ReplaceFile(path, original, []byte("replacement"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v, want ErrChanged", err)
	}
	if got := readContents(t, path); !bytes.Equal(got, []byte("changed concurrently")) {
		t.Fatalf("target contents = %q, want the concurrent write preserved", got)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestReplaceFileReadOnlyDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod directory: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Errorf("restore directory permissions: %v", err)
		}
	})

	status, err := ReplaceFile(path, []byte("original"), []byte("replacement"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrTempFile) {
		t.Fatalf("err = %v, want ErrTempFile", err)
	}
	if got := readContents(t, path); !bytes.Equal(got, []byte("original")) {
		t.Fatalf("target contents = %q, want original", got)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestReplaceFileReplacementFailure(t *testing.T) {
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	useBeforeRename(t, func() error { return errors.New("injected rename failure") })

	status, err := ReplaceFile(path, []byte("original"), []byte("replacement"))
	if status != StatusUnchanged {
		t.Fatalf("status = %v, want StatusUnchanged", status)
	}
	if !errors.Is(err, ErrReplacement) {
		t.Fatalf("err = %v, want ErrReplacement", err)
	}
	if got := readContents(t, path); !bytes.Equal(got, []byte("original")) {
		t.Fatalf("target contents = %q, want original", got)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestReplaceFileDurabilityFailure(t *testing.T) {
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	useAfterRename(t, func() error { return errors.New("injected sync failure") })

	status, err := ReplaceFile(path, []byte("original"), []byte("replacement"))
	if status != StatusReplacedDurabilityUncertain {
		t.Fatalf("status = %v, want StatusReplacedDurabilityUncertain", status)
	}
	if !errors.Is(err, ErrDurability) {
		t.Fatalf("err = %v, want ErrDurability", err)
	}
	if got := readContents(t, path); !bytes.Equal(got, []byte("replacement")) {
		t.Fatalf("target contents = %q, want the committed replacement", got)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestReplaceFilePreservesSpecialPermissionBits(t *testing.T) {
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o755)
	// os.Chmod takes a FileMode, where setuid is ModeSetuid rather than the
	// raw 04000 bit, so set the inode mode directly.
	if err := syscall.Chmod(path, 0o4755); err != nil {
		t.Fatalf("chmod target: %v", err)
	}

	status, err := ReplaceFile(path, []byte("original"), []byte("replacement"))
	if err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	if status != StatusReplaced {
		t.Fatalf("status = %v, want StatusReplaced", status)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat replacement: %v", err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("unexpected stat representation %T", info.Sys())
	}
	if got := stat.Mode & 0o7777; got != 0o4755 {
		t.Fatalf("mode = %#o, want 04755", got)
	}
	assertNoTemporaryFiles(t, dir)
}

func TestVerifyDirectoryDetectsRetarget(t *testing.T) {
	parent := t.TempDir()
	directory := filepath.Join(parent, "dir")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatalf("create directory: %v", err)
	}
	handle, err := os.Open(directory)
	if err != nil {
		t.Fatalf("open directory: %v", err)
	}
	defer func() {
		if err := handle.Close(); err != nil {
			t.Errorf("close directory: %v", err)
		}
	}()
	if err := verifyDirectory(int(handle.Fd()), directory); err != nil {
		t.Fatalf("verify original directory: %v", err)
	}

	if err := os.Rename(directory, filepath.Join(parent, "moved")); err != nil {
		t.Fatalf("move directory: %v", err)
	}
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatalf("recreate directory: %v", err)
	}
	if err := verifyDirectory(int(handle.Fd()), directory); !errors.Is(err, ErrParentChanged) {
		t.Fatalf("err = %v, want ErrParentChanged", err)
	}
}

func TestReplaceFilePreservesOwnership(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("changing ownership requires root")
	}
	dir := t.TempDir()
	path := writeTarget(t, dir, "target.conf", []byte("original"), 0o644)
	if err := os.Chown(path, 65534, 65534); err != nil {
		t.Fatalf("chown target: %v", err)
	}

	status, err := ReplaceFile(path, []byte("original"), []byte("replacement"))
	if err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	if status != StatusReplaced {
		t.Fatalf("status = %v, want StatusReplaced", status)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat replacement: %v", err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("unexpected stat representation %T", info.Sys())
	}
	if stat.Uid != 65534 || stat.Gid != 65534 {
		t.Fatalf("ownership = %d:%d, want 65534:65534", stat.Uid, stat.Gid)
	}
	assertNoTemporaryFiles(t, dir)
}
