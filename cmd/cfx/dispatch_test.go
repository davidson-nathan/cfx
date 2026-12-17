package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandContract(t *testing.T) {
	cases := []struct {
		args   []string
		input  string
		status int
	}{
		{nil, "", 0}, {[]string{"--help"}, "", 0}, {[]string{"--version"}, "", 0},
		{[]string{"query", "--help"}, "", 0}, {[]string{"fmt", "--help"}, "", 0},
		{[]string{"validate", "--help"}, "", 0}, {[]string{"diff", "--help"}, "", 0},
		{[]string{"."}, "", 2}, {[]string{"--mode", "cfx"}, "", 2},
		{[]string{"unknown"}, "", 2}, {[]string{"query", "--version"}, "", 2},
		{[]string{"query", "--mode", "cfx", "--mode", "ini"}, "", 2},
		{[]string{"query", "--mode", "cfx", "--", "validate"}, "a=1", 1},
		{[]string{"query", "--mode", "cfx", "."}, "a=1", 0},
		{[]string{"query", "--mode", "cfx", "-e", "false"}, "a=1", 1},
		{[]string{"query", "--mode", "cfx", "--limit", "input-bytes=2"}, "a=1", 1},
		{[]string{"fmt", "--mode", "cfx", "--check"}, "a=1", 1},
		{[]string{"validate", "--mode", "cfx", "--json"}, "a=[", 1},
		{[]string{"diff"}, "", 2},
	}
	for _, c := range cases {
		var out, errout bytes.Buffer
		if got := run(c.args, strings.NewReader(c.input), &out, &errout); got != c.status {
			t.Errorf("%v: status %d want %d, stdout %q stderr %q", c.args, got, c.status, out.String(), errout.String())
		}
	}
}

func TestAliases(t *testing.T) {
	for _, pair := range [][2]string{{"query", "q"}, {"validate", "v"}} {
		for _, args := range [][]string{{"--help"}, {"--mode", "cfx"}, {"--mode", "cfx", "--json"}, {"--bad"}, {"--mode", "cfx", "--mode", "ini"}} {
			var outputs [2][3]string
			for i, name := range pair {
				var out, errout bytes.Buffer
				status := run(append([]string{name}, args...), strings.NewReader("a=1\na=2"), &out, &errout)
				outputs[i] = [3]string{string(rune(status)), out.String(), errout.String()}
			}
			if outputs[0] != outputs[1] {
				t.Errorf("%v %v: aliases differ", pair, args)
			}
		}
	}
}

func TestCommandErrorsKeepStdoutEmpty(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		input      string
		status     int
		diagnostic string
	}{
		{"unknown command", []string{"missing"}, "", 2, "unknown command"},
		{"root query rejected", []string{".", "app.cfx"}, "", 2, "unknown command"},
		{"query usage", []string{"query", "--mode"}, "", 2, "requires a value"},
		{"query version misplaced", []string{"query", "--version"}, "", 2, "unknown option"},
		{"query input limit", []string{"query", "--mode", "cfx", "--limit", "input-bytes=1"}, "a=1", 1, "limit exceeded"},
		{"query parse failure", []string{"query", "--mode", "cfx"}, "a=[", 1, "cfx:"},
		{"format invalid input", []string{"fmt", "--mode", "cfx"}, "a=[", 2, "cfx:"},
		{"validate usage", []string{"validate", "--unknown"}, "", 2, "unknown option"},
		{"validate invalid input", []string{"validate", "--mode", "cfx"}, "a=[", 1, "-:"},
		{"diff missing operands", []string{"diff"}, "", 2, "cfx:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errout bytes.Buffer
			status := run(tc.args, strings.NewReader(tc.input), &out, &errout)
			if status != tc.status || out.Len() != 0 || !strings.Contains(errout.String(), tc.diagnostic) {
				t.Fatalf("status=%d stdout=%q stderr=%q", status, out.String(), errout.String())
			}
		})
	}
}

func TestDashPrefixedPaths(t *testing.T) {
	// Relative names must begin with a dash to exercise option parsing.
	file, err := os.CreateTemp(".", "-cfx-cli-test-*.cfx")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Base(file.Name())
	t.Cleanup(func() { _ = os.Remove(path) })
	if _, err := io.WriteString(file, "a = 1\n"); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args   []string
		output string
	}{
		{[]string{"query", ".", "--", path}, "a = 1\n"},
		{[]string{"fmt", "--", path}, "a = 1\n"},
		{[]string{"validate", "--", path}, ""},
		{[]string{"diff", "--", path, path}, ""},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			var out, errout bytes.Buffer
			status := run(tc.args, strings.NewReader(""), &out, &errout)
			if status != 0 || out.String() != tc.output || errout.Len() != 0 {
				t.Fatalf("%v: status=%d stdout=%q stderr=%q", tc.args, status, out.String(), errout.String())
			}
		})
	}
}
