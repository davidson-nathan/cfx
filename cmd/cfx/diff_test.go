package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffCLI(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, "left.conf")
	right := filepath.Join(dir, "right.cfx")
	invalid := filepath.Join(dir, "invalid.cfx")
	for path, text := range map[string]string{left: "port = 80\n", right: "port = \"80\"\n", invalid: "port = [\n"} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		args   []string
		stdin  string
		status int
		output string
	}{
		{"mixed equal", []string{"diff", left, right}, "", 0, ""},
		{"equal JSON", []string{"diff", "--json", left, right}, "", 0, "{\"version\":1,\"changes\":[]}\n"},
		{"stdin", []string{"diff", "--mode", "cfx", "--json", right, "-"}, "port = 80\n", 1, "{\"version\":1,\"changes\":[{\"kind\":\"value\",\"op\":\"replace\",\"path\":[\"port\"],\"before\":{\"kind\":\"string\",\"value\":\"80\"},\"after\":{\"kind\":\"integer\",\"value\":\"80\"}}]}\n"},
		{"human", []string{"diff", "--mode", "cfx", right, "-"}, "port = 80\n", 1, "value replace $[\"port\"]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			status := run(tc.args, strings.NewReader(tc.stdin), &out, &stderr)
			if status != tc.status || out.String() != tc.output || stderr.Len() != 0 {
				t.Fatalf("status=%d stdout=%q stderr=%q", status, out.String(), stderr.String())
			}
			if strings.Contains(tc.output, "\"version\"") && !json.Valid(out.Bytes()) {
				t.Fatal("invalid JSON")
			}
		})
	}
	for _, args := range [][]string{
		{"diff"}, {"diff", "-", "-"}, {"diff", left, "-"}, {"diff", left, invalid},
		{"diff", left, filepath.Join(dir, "missing.cfx")},
		{"diff", "--limit", "input-bytes=1", left, right},
		{"diff", "--limit", "visited-elements=1", left, right},
		{"diff", "--limit", "output-bytes=1", "--json", left, right},
		{"diff", "--mode", "cfx", "--json", "--limit", "results=1", right, "-"},
	} {
		var out, stderr bytes.Buffer
		status := run(args, strings.NewReader("port = 81\nextra = true\n"), &out, &stderr)
		if status != 2 || out.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%v: status=%d stdout=%q stderr=%q", args, status, out.String(), stderr.String())
		}
	}
	var stderr bytes.Buffer
	if status := run([]string{"diff", "--json", left, right}, nil, &failingWriter{}, &stderr); status != 2 || !strings.Contains(stderr.String(), "output error") {
		t.Fatalf("writer failure: %d %q", status, stderr.String())
	}
	for path, want := range map[string]string{left: "port = 80\n", right: "port = \"80\"\n"} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("modified %s: %q %v", path, data, err)
		}
	}
}
