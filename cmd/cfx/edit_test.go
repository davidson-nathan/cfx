package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// editCase drives one command through run. A nonempty stderr is matched as a
// substring because diagnostics carry library positions; successful cases must
// leave stderr empty.
type editCase struct {
	name   string
	args   []string
	stdin  string
	stdout string
	stderr string
	status int
}

func runEditCases(t *testing.T, cases []editCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			status := run(tc.args, strings.NewReader(tc.stdin), &stdout, &stderr)
			if status != tc.status {
				t.Fatalf("status = %d, want %d; stdout=%q stderr=%q", status, tc.status, stdout.String(), stderr.String())
			}
			if stdout.String() != tc.stdout {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tc.stdout)
			}
			if tc.stderr == "" {
				if stderr.Len() != 0 {
					t.Fatalf("stderr = %q, want empty", stderr.String())
				}
			} else if !strings.Contains(stderr.String(), tc.stderr) {
				t.Fatalf("stderr = %q, want it to contain %q", stderr.String(), tc.stderr)
			}
		})
	}
}

func TestEditSetAndDeleteOnStdout(t *testing.T) {
	runEditCases(t, []editCase{
		{
			name:   "set replaces a scalar and keeps comments",
			args:   []string{"set", "--mode", "cfx", "-", "a", "3"},
			stdin:  "# keep\na = 1 # inline\nb = 2\n",
			stdout: "# keep\na = 3 # inline\nb = 2\n",
		},
		{
			name:   "set inserts under an existing section",
			args:   []string{"set", "--mode", "cfx", "-", "server.host", `"localhost"`},
			stdin:  "[server]\nport = 8080\n",
			stdout: "[server]\nport = 8080\nhost = \"localhost\"\n",
		},
		{
			name:   "set with a missing parent is rejected",
			args:   []string{"set", "--mode", "cfx", "-", "missing.key", "1"},
			stdin:  "a = 1\n",
			stderr: "parent path",
			status: 1,
		},
		{
			name:   "set on a section path is rejected",
			args:   []string{"set", "--mode", "cfx", "-", "server", "1"},
			stdin:  "[server]\nport = 1\n",
			stderr: "table or section",
			status: 1,
		},
		{
			name:   "set on an array value is rejected",
			args:   []string{"set", "--mode", "cfx", "-", "items", "5"},
			stdin:  "items = [1, 2]\n",
			stderr: "array",
			status: 1,
		},
		{
			name:   "set preserves CRLF line endings",
			args:   []string{"set", "--mode", "cfx", "-", "b", "3"},
			stdin:  "a = 1\r\nb = 2\r\n",
			stdout: "a = 1\r\nb = 3\r\n",
		},
		{
			name:   "set preserves a BOM",
			args:   []string{"set", "--mode", "cfx", "-", "a", "2"},
			stdin:  "\ufeffa = 1\n",
			stdout: "\ufeffa = 2\n",
		},
		{
			name:   "set with a nested quoted key",
			args:   []string{"set", "--mode", "cfx", "-", `a."b.c"`, "2"},
			stdin:  "[a]\n\"b.c\" = 1\n",
			stdout: "[a]\n\"b.c\" = 2\n",
		},
		{
			name:   "set with an escaped key",
			args:   []string{"set", "--mode", "cfx", "-", `a\.b`, "9"},
			stdin:  "\"a.b\" = 2\n",
			stdout: "\"a.b\" = 9\n",
		},
		{
			name:   "set an inline array member is rejected",
			args:   []string{"set", "--mode", "cfx", "-", "items[1].name", `"c"`},
			stdin:  "items = [\n  { name = \"a\" },\n  { name = \"b\" },\n]\n",
			stderr: `cannot set "items[1].name": the target is an inline container member, not an editable assignment`,
			status: 1,
		},
		{
			name:   "set an array element is rejected",
			args:   []string{"set", "--mode", "cfx", "-", "items[1]", "5"},
			stdin:  "items = [1, 2]\n",
			stderr: `cannot set "items[1]": the target is an array element, not an editable assignment`,
			status: 1,
		},
		{
			name:   "delete an array element is rejected",
			args:   []string{"delete", "--mode", "cfx", "-", "items[1]"},
			stdin:  "items = [1, 2]\n",
			stderr: `cannot delete "items[1]": the target is an array element, not an editable assignment`,
			status: 1,
		},
		{
			name:   "set an array-of-tables assignment with a bare index",
			args:   []string{"set", "--mode", "cfx", "-", "items.1.name", `"c"`},
			stdin:  "[[items]]\nname = \"a\"\n---\nname = \"b\"\n",
			stdout: "[[items]]\nname = \"a\"\n---\nname = \"c\"\n",
		},
		{
			name:   "delete an array-of-tables assignment with a bare index",
			args:   []string{"delete", "--mode", "cfx", "-", "items.1.name"},
			stdin:  "[[items]]\nname = \"a\"\n---\nname = \"b\"\n",
			stdout: "[[items]]\nname = \"a\"\n---\n",
		},
		{
			name:   "delete the last member of a dotted assignment table",
			args:   []string{"delete", "--mode", "cfx", "-", "server.host"},
			stdin:  "server.host = \"x\"\nother = 1\n",
			stdout: "other = 1\n",
		},
		{
			name:   "set a missing key under a dotted assignment table",
			args:   []string{"set", "--mode", "cfx", "-", "server.port", "80"},
			stdin:  "server.host = \"x\"\n",
			stdout: "server.host = \"x\"\nserver.port = 80\n",
		},
		{
			name:   "set rejects a value with a trailing statement as exit 1",
			args:   []string{"set", "--mode", "cfx", "-", "a", "1 2"},
			stdin:  "a = 0\n",
			stderr: "invalid VALUE",
			status: 1,
		},
		{
			name:   "set rejects an invalid literal as exit 1",
			args:   []string{"set", "--mode", "cfx", "-", "a", "["},
			stdin:  "a = 0\n",
			stderr: "invalid VALUE",
			status: 1,
		},
		{
			name:   "conf set replaces an existing value",
			args:   []string{"set", "--mode", "conf", "-", "key", "new"},
			stdin:  "key = old\nother = x\n",
			stdout: "key = new\nother = x\n",
		},
		{
			name:   "conf set inserts under an existing section",
			args:   []string{"set", "--mode", "conf", "-", "s.j", "2"},
			stdin:  "[s]\nk = 1\n",
			stdout: "[s]\nk = 1\nj = 2\n",
		},
		{
			name:   "conf delete removes an assignment",
			args:   []string{"delete", "--mode", "conf", "-", "key"},
			stdin:  "key = old\nother = x\n",
			stdout: "other = x\n",
		},
		{
			name:   "ini set replaces an existing value",
			args:   []string{"set", "--mode", "ini", "-", "key", "new"},
			stdin:  "key = old\n",
			stdout: "key = new\n",
		},
		{
			name:   "ini delete removes an assignment",
			args:   []string{"delete", "--mode", "ini", "-", "key"},
			stdin:  "key = old\nother = x\n",
			stdout: "other = x\n",
		},
		{
			name:   "delete removes the assignment assertion",
			args:   []string{"delete", "--mode", "cfx", "-", "a"},
			stdin:  "a: int = 1\nb = 2\n",
			stdout: "b = 2\n",
		},
		{
			name:   "delete of a missing target is rejected",
			args:   []string{"delete", "--mode", "cfx", "-", "b"},
			stdin:  "a = 1\n",
			stderr: "cannot delete",
			status: 1,
		},
		{
			name:   "delete of a section is rejected",
			args:   []string{"delete", "--mode", "cfx", "-", "server"},
			stdin:  "[server]\nport = 1\n",
			stderr: "names a section",
			status: 1,
		},
		{
			name:   "assertion is preserved on a retained assignment",
			args:   []string{"set", "--mode", "cfx", "-", "b", "3"},
			stdin:  "a: int = 1\nb = 2\n",
			stdout: "a: int = 1\nb = 3\n",
		},
		{
			name:   "an edit that violates an assertion is rejected",
			args:   []string{"set", "--mode", "cfx", "-", "a", `"x"`},
			stdin:  "a: int = 1\n",
			stderr: "cfx:",
			status: 1,
		},
	})
}

func TestEditUsageErrors(t *testing.T) {
	runEditCases(t, []editCase{
		{name: "unknown flag", args: []string{"set", "--bogus"}, stderr: "unknown option", status: 2},
		{name: "duplicate mode", args: []string{"set", "--mode", "cfx", "--mode", "ini", "-", "a", "1"}, stderr: "duplicate", status: 2},
		{name: "duplicate write", args: []string{"set", "--write", "--write", "-", "a", "1"}, stderr: "duplicate", status: 2},
		{name: "missing value positional", args: []string{"set", "--mode", "cfx", "-", "a"}, stderr: "requires PATH, KEY, and VALUE", status: 2},
		{name: "extra set positional", args: []string{"set", "--mode", "cfx", "-", "a", "1", "2"}, stderr: "too many positional", status: 2},
		{name: "missing delete key", args: []string{"delete", "--mode", "cfx", "-"}, stderr: "requires PATH and KEY", status: 2},
		{name: "extra delete positional", args: []string{"delete", "--mode", "cfx", "-", "a", "b"}, stderr: "too many positional", status: 2},
		{name: "write with stdin", args: []string{"set", "--mode", "cfx", "--write", "-", "a", "1"}, stderr: "--write requires a file path", status: 2},
		{name: "stdin requires a concrete mode", args: []string{"set", "-", "a", "1"}, stderr: "mode auto requires a filename", status: 2},
		{name: "invalid mode name", args: []string{"set", "--mode", "bad", "-", "a", "1"}, stderr: "unknown mode", status: 2},
	})
}

func TestEditStdoutModeDoesNotWriteFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.cfx")
	if err := os.WriteFile(path, []byte("a = 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	status := run([]string{"set", "--mode", "cfx", path, "a", "2"}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.String() != "a = 2\n" {
		t.Fatalf("stdout: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "a = 1\n" {
		t.Fatalf("stdout mode changed file to %q, %v", got, err)
	}
}
