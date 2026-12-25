package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidson-nathan/cfx/cmd/cfx/config"
)

func TestMergeCLI(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, "left.cfx")
	right := filepath.Join(dir, "right.cfx")
	conf := filepath.Join(dir, "layer.conf")
	ini := filepath.Join(dir, "layer.ini")
	bad := filepath.Join(dir, "bad.cfx")
	files := map[string]string{
		left:  "server = { host = \"one\", port = 80 }\nvalues = [1, 2]\n",
		right: "server = { port = 81 }\nactive = true\n",
		conf:  "name = first\n",
		ini:   "name = second\n",
		bad:   "server = [\n",
	}
	for path, contents := range files {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}

	var helpOut, helpErr bytes.Buffer
	if status := run([]string{"merge", "--help"}, strings.NewReader(""), &helpOut, &helpErr); status != 0 ||
		!strings.Contains(helpOut.String(), "Usage: cfx merge") || helpErr.Len() != 0 {
		t.Fatalf("help: status=%d stdout=%q stderr=%q", status, helpOut.String(), helpErr.String())
	}
	var rootOut, rootErr bytes.Buffer
	if status := run([]string{"--help"}, strings.NewReader(""), &rootOut, &rootErr); status != 0 ||
		!strings.Contains(rootOut.String(), "merge      Merge configuration documents") {
		t.Fatalf("root help: status=%d stdout=%q stderr=%q", status, rootOut.String(), rootErr.String())
	}

	for _, tc := range []struct {
		name   string
		args   []string
		stdin  string
		output string
	}{
		{
			name:   "nested merge",
			args:   []string{"merge", left, right},
			output: "active = true\nvalues = [1, 2]\n\n[server]\nhost = \"one\"\nport = 81\n",
		},
		{
			name:   "explicit mode and output",
			args:   []string{"merge", "--mode", "cfx", "--output", "cfx", left, right},
			output: "active = true\nvalues = [1, 2]\n\n[server]\nhost = \"one\"\nport = 81\n",
		},
		{
			name:   "mixed explicit output",
			args:   []string{"merge", "--output", "cfx", conf, ini},
			output: "name = \"second\"\n",
		},
		{
			name:   "single stdin",
			args:   []string{"merge", "--mode", "cfx", right, "-"},
			stdin:  "active = true\n",
			output: "active = true\n\n[server]\nport = 81\n",
		},
		{
			name:   "uppercase extension auto",
			args:   []string{"merge", left, filepath.Join(dir, "upper.CFX")},
			output: "active = true\nvalues = [1, 2]\n\n[server]\nhost = \"one\"\nport = 80\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := tc.args
			if tc.name == "uppercase extension auto" {
				upper := filepath.Join(dir, "upper.CFX")
				if err := os.WriteFile(upper, []byte("active = true\n"), 0600); err != nil {
					t.Fatal(err)
				}
				args = []string{"merge", left, upper}
			}
			var out, stderr bytes.Buffer
			status := run(args, strings.NewReader(tc.stdin), &out, &stderr)
			if status != 0 || out.String() != tc.output || stderr.Len() != 0 {
				t.Fatalf("status=%d stdout=%q stderr=%q", status, out.String(), stderr.String())
			}
			parsed, err := config.ParseBytes(out.Bytes(), config.ModeCfx, config.Limits{})
			if err != nil {
				t.Fatalf("reparse output: %v", err)
			}
			if parsed == nil {
				t.Fatal("merge output did not produce a document")
			}
		})
	}

	var lastDiagnostic string
	for attempt := 0; attempt < 2; attempt++ {
		var out, stderr bytes.Buffer
		status := run([]string{"merge", "--conflict", "error", left, right}, strings.NewReader(""), &out, &stderr)
		if status != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), right+":") ||
			!strings.Contains(stderr.String(), "server.port") || strings.Contains(stderr.String(), `= 80`) || strings.Contains(stderr.String(), `= 81`) {
			t.Fatalf("conflict diagnostic: status=%d stdout=%q stderr=%q", status, out.String(), stderr.String())
		}
		if attempt > 0 && stderr.String() != lastDiagnostic {
			t.Fatalf("nondeterministic diagnostics: %q != %q", stderr.String(), lastDiagnostic)
		}
		lastDiagnostic = stderr.String()
	}

	for _, tc := range []struct {
		args   []string
		status int
	}{
		{[]string{"merge"}, 2},
		{[]string{"merge", left}, 2},
		{[]string{"merge", left, ""}, 2},
		{[]string{"merge", "-", "-"}, 2},
		{[]string{"merge", "-", right}, 1},
		{[]string{"merge", "--mode", "unknown", left, right}, 2},
		{[]string{"merge", "--mode", "cfx", "--mode", "conf", left, right}, 2},
		{[]string{"merge", "--output", "unknown", left, right}, 2},
		{[]string{"merge", "--output", "conf", left, right}, 1},
		{[]string{"merge", "--conflict", "unknown", left, right}, 2},
		{[]string{"merge", "--mode", "auto", "-", right}, 1},
		{[]string{"merge", "--output", "auto", conf, ini}, 2},
		{[]string{"merge", "--output", "AUTO", conf, ini}, 2},
		{[]string{"merge", "--output", " auto ", conf, ini}, 2},
		{[]string{"merge", "--output", "", conf, ini}, 2},
		{[]string{"merge", "--limit", "results=1", left, right}, 2},
		{[]string{"merge", "--limit", "input-bytes=1", left, right}, 1},
		{[]string{"merge", "--limit", "visited-elements=1", left, right}, 1},
		{[]string{"merge", "--limit", "output-bytes=1", left, right}, 1},
		{[]string{"merge", "--conflict", "error", left, right}, 1},
		{[]string{"merge", left, bad}, 1},
		{[]string{"merge", left, filepath.Join(dir, "missing.cfx")}, 1},
	} {
		var out, stderr bytes.Buffer
		status := run(tc.args, strings.NewReader("active = true\n"), &out, &stderr)
		if status != tc.status || out.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%v: status=%d want=%d stdout=%q stderr=%q", tc.args, status, tc.status, out.String(), stderr.String())
		}
	}

	var boundedOut, boundedErr bytes.Buffer
	if status := run([]string{"merge", "--mode", "cfx", "--limit", "input-bytes=40", right, "-"},
		strings.NewReader("active = true\n"), &boundedOut, &boundedErr); status != 1 || boundedOut.Len() != 0 {
		t.Fatalf("aggregate byte limit: status=%d stdout=%q stderr=%q", status, boundedOut.String(), boundedErr.String())
	}

	for _, args := range [][]string{
		{"merge", left, right},
		{"merge", "--mode", "cfx", right, "-"},
	} {
		var first, second, stderr bytes.Buffer
		if status := run(args, strings.NewReader("active = true\n"), &first, &stderr); status != 0 {
			t.Fatalf("first run %v: %d %q", args, status, stderr.String())
		}
		if status := run(args, strings.NewReader("active = true\n"), &second, &stderr); status != 0 || !bytes.Equal(first.Bytes(), second.Bytes()) {
			t.Fatalf("nondeterministic output %v: %d %q != %q", args, status, first.String(), second.String())
		}
	}
}
