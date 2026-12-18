//go:build !linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditWriteUnsupportedPlatform(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.cfx")
	if err := os.WriteFile(path, []byte("a = 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	status := run([]string{"set", "--mode", "cfx", "--write", path, "a", "2"}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "atomically on this platform") {
		t.Fatalf("write: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "a = 1\n" {
		t.Fatalf("unsupported write changed file to %q, %v", got, err)
	}
}
