//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditWriteMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.cfx")
	if err := os.WriteFile(path, []byte("a = 1\nb = 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	status := run([]string{"set", "--mode", "cfx", "--write", path, "a", "3"}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "wrote") {
		t.Fatalf("write: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "a = 3\nb = 2\n" {
		t.Fatalf("file = %q, %v", got, err)
	}

	// Unchanged content is reported without touching the file.
	if err := os.WriteFile(path, []byte("a = 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	status = run([]string{"set", "--mode", "cfx", "--write", path, "a", "3"}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "unchanged") {
		t.Fatalf("unchanged: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "a = 3\n" {
		t.Fatalf("unchanged file = %q, %v", got, err)
	}
}

func TestEditWriteSymlinkFailsWithoutSideEffects(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.cfx")
	link := filepath.Join(dir, "link.cfx")
	if err := os.WriteFile(target, []byte("a = 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var stdout, stderr bytes.Buffer
	status := run([]string{"set", "--mode", "cfx", "--write", link, "a", "2"}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "symbolic link") {
		t.Fatalf("symlink: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "a = 1\n" {
		t.Fatalf("target changed to %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		names := make([]string, len(entries))
		for i, entry := range entries {
			names[i] = entry.Name()
		}
		t.Fatalf("directory has leftover files: %v", names)
	}
}
