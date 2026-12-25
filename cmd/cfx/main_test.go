package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/davidson-nathan/cfx/cmd/cfx/config"
	"github.com/davidson-nathan/cfx/cmd/cfx/query"
)

// Exercise query behavior through the public command dispatcher.
func runQueryCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return run(append([]string{"query"}, args...), stdin, stdout, stderr)
}

type invocation struct {
	args   []string
	stdin  string
	stdout string
	stderr string
	status int
}

func TestCLIOutputAndDiagnostics(t *testing.T) {
	tests := []invocation{
		{args: []string{"--mode", "cfx", "{enabled: .enabled}"}, stdin: "enabled = true\n", stdout: "enabled = true\n", status: 0},
		{args: []string{"--mode", "conf", "."}, stdin: "port = 8080\n", stdout: "port = 8080\n", status: 0},
		{args: []string{"--mode", "ini", "."}, stdin: "host = localhost\n", stdout: "host = localhost\n", status: 0},
		{args: []string{"--mode", "conf", ".server.port"}, stdin: "[server]\nport = 8080\n", stderr: "cfx: evaluation at byte 0 (line 1, column 1): nested path lookup is not allowed\n", status: 1},
		{args: []string{"--mode", "ini", "{server: .server}"}, stdin: "[server]\nport = 8080\n", stdout: "[server]\nport = 8080\n", status: 0},
		{args: []string{"--mode", "cfx", "{server: .server}"}, stdin: "[server]\nport = 8080\n", stdout: "[server]\nport = 8080\n", status: 0},
		{args: []string{"--mode", "conf", "--output", "conf", "."}, stdin: "host = localhost\n", stdout: "host = localhost\n", status: 0},
		{args: []string{"--mode", "cfx", `{port: .port}`}, stdin: "port = 8080\n", stdout: "port = 8080\n", status: 0},
		{args: []string{"--mode", "cfx", "--output", "auto", "."}, stdin: "name = \"demo\"\n", stdout: "name = \"demo\"\n", status: 0},
		{args: []string{"--mode", "cfx", "--null-input", "{}"}, stdout: "\n", status: 0},
		{args: []string{"--mode", "cfx", "--exit-status", "false"}, stdin: "", stderr: "cfx: result 0: configuration output requires a single object/table result\n", status: 1},
		{args: []string{"--mode", "cfx", "--exit-status", "empty"}, stdin: "", status: 1},
		{args: []string{"--mode", "cfx", `("safe", 1)`}, stdin: "", stderr: "cfx: result 0: configuration output requires a single object/table result\n", status: 1},
		{args: []string{"--mode", "cfx", ".items[]"}, stdin: "items = [1, 2]\n", stderr: "cfx: result 0: configuration output requires a single object/table result\n", status: 1},
		{args: []string{"--mode", "auto", "."}, stdin: "host = x\n", stderr: "cfx: mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx\n", status: 1},
		{args: []string{"--mode", "auto", "--null-input", "type"}, stderr: "cfx: mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx\n", status: 1},
		{args: []string{"--mode", "cfx", "--compact"}, stderr: "cfx: unknown option \"--compact\"\nTry 'cfx query --help' for usage.\n", status: 2},
		{args: []string{"--bogus"}, stderr: "cfx: unknown option \"--bogus\"\nTry 'cfx query --help' for usage.\n", status: 2},
		{args: []string{"--mode", "cfx", "--mode", "ini"}, stderr: "cfx: duplicate --mode option\nTry 'cfx query --help' for usage.\n", status: 2},
		{args: []string{"--limit", "unknown=1"}, stderr: "cfx: unknown limit \"unknown\"\nTry 'cfx query --help' for usage.\n", status: 2},
	}
	for _, tc := range tests {
		name := strings.Join(tc.args, " ")
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			status := runQueryCLI(tc.args, strings.NewReader(tc.stdin), &stdout, &stderr)
			if status != tc.status || stdout.String() != tc.stdout || stderr.String() != tc.stderr {
				t.Fatalf("got status=%d stdout=%q stderr=%q; want status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String(), tc.status, tc.stdout, tc.stderr)
			}
		})
	}
}

func TestQueryFromFileAndInputLimits(t *testing.T) {
	dir := t.TempDir()
	queryPath := filepath.Join(dir, "query.txt")
	if err := os.WriteFile(queryPath, []byte(".value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "cfx", "--from-file", queryPath}, strings.NewReader("value = 7\n"), &stdout, &stderr)
	if status != 1 || stdout.String() != "" || !strings.Contains(stderr.String(), "configuration output requires a single object/table result") {
		t.Fatalf("from-file: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	inputPath := filepath.Join(dir, "input.cfx")
	if err := os.WriteFile(inputPath, []byte("value = 8\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "auto", "--from-file", queryPath, inputPath}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.String() != "" || !strings.Contains(stderr.String(), "configuration output requires a single object/table result") {
		t.Fatalf("from-file with path: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "cfx", "--limit", "input-bytes=2"}, strings.NewReader("abc"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: input error: input byte limit exceeded\n" {
		t.Fatalf("bounded input: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "cfx", "--limit", "input-bytes=10", "."}, strings.NewReader("value = 8\n"), &stdout, &stderr)
	if status != 0 || stdout.String() != "value = 8\n" || stderr.Len() != 0 {
		t.Fatalf("stdin at limit: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "auto", "--limit", "input-bytes=10", ".", inputPath}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.String() != "value = 8\n" || stderr.Len() != 0 {
		t.Fatalf("file at limit: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "auto", "--limit", "input-bytes=9", ".", inputPath}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: input error: input byte limit exceeded\n" {
		t.Fatalf("file over limit: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	brokenPath := filepath.Join(dir, "broken.cfx")
	if err := os.WriteFile(brokenPath, []byte("broken = [\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "auto", ".", brokenPath}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "cfx:") || strings.Contains(stderr.String(), "input error") {
		t.Fatalf("file parse error: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

// sizeHintReader reports a content size hint that may be smaller than the
// bytes it yields, modeling a file whose size changes after it is opened.
type sizeHintReader struct {
	data []byte
	hint int64
	read int64
}

func (r *sizeHintReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	r.read += int64(n)
	return n, nil
}

func (r *sizeHintReader) Size() int64 { return r.hint }

func TestReadBoundedSizeHint(t *testing.T) {
	const limit = 8
	hinted := &sizeHintReader{data: []byte("0123456789abcdef"), hint: 1}
	data, err := readBounded(hinted, limit)
	if !errors.Is(err, errInputLimit) || data != nil {
		t.Fatalf("readBounded = %q, %v; want nil, %v", data, err, errInputLimit)
	}
	if hinted.read > limit+1 {
		t.Fatalf("read %d bytes from a hinted reader, want at most %d", hinted.read, limit+1)
	}
	exact := &sizeHintReader{data: []byte("01234567"), hint: limit}
	data, err = readBounded(exact, limit)
	if err != nil || string(data) != "01234567" {
		t.Fatalf("exact read = %q, %v", data, err)
	}
}

func TestOutputLimitBoundary(t *testing.T) {
	const queryText = "{a: 1}, {b: 2}"
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "cfx", "--null-input", queryText}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.String() != "a = 1\nb = 2\n" || stderr.Len() != 0 {
		t.Fatalf("baseline: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	exact := stdout.Len()
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "cfx", "--null-input", "--limit", "output-bytes=" + strconv.Itoa(exact), queryText}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.String() != "a = 1\nb = 2\n" || stderr.Len() != 0 {
		t.Fatalf("at limit: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "cfx", "--null-input", "--limit", "output-bytes=" + strconv.Itoa(exact-1), queryText}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: output byte limit exceeded\n" {
		t.Fatalf("over limit: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestConfigurationOutputRequiresRepresentableObject(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "cfx", "--output", "ini", "."}, strings.NewReader("count = 4\n"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: ini: result 0: count: ini cannot represent number at count; convert with tostring when a string is intended\n" {
		t.Fatalf("conversion: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "cfx", "--output", "cfx", ".value"}, strings.NewReader("value = 4\n"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: result 0: configuration output requires a single object/table result\n" {
		t.Fatalf("scalar conversion: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestDefaultOutputFollowsResolvedInputMode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "auto", ".", filepath.Join(t.TempDir(), "app.cfx")}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "input error") {
		t.Fatalf("missing auto-mode input: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}

	path := filepath.Join(t.TempDir(), "app.cfx")
	if err := os.WriteFile(path, []byte("name = \"demo\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "auto", ".", path}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.String() != "name = \"demo\"\n" || stderr.Len() != 0 {
		t.Fatalf("default cfx output: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestInvocationBuffersBeforeOutputAndReportsWriterFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "cfx", `("safe", 1)`}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 {
		t.Fatalf("failed later result leaked output: status=%d stdout=%q", status, stdout.String())
	}
	failed := &failingWriter{}
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "cfx", "true"}, strings.NewReader(""), failed, &stderr)
	if status != 1 || !strings.Contains(stderr.String(), "configuration output requires a single object/table result") {
		t.Fatalf("writer failure: status=%d stderr=%q", status, stderr.String())
	}
	partial := &prefixWriter{}
	stderr.Reset()
	status = runQueryCLI([]string{"--mode", "cfx", "."}, strings.NewReader("key = \"value\"\n"), partial, &stderr)
	if status != 1 || string(partial.data) != "ke" || !strings.Contains(stderr.String(), "cfx: output error: writer failed") {
		t.Fatalf("partial writer failure: status=%d output=%q stderr=%q", status, partial.data, stderr.String())
	}
}

type failingWriter struct{}

func (*failingWriter) Write([]byte) (int, error) { return 0, errWriter }

var errWriter = errors.New("writer failed")

type prefixWriter struct {
	data []byte
}

func (w *prefixWriter) Write(data []byte) (int, error) {
	if len(w.data) > 0 {
		return 0, errWriter
	}
	w.data = append(w.data, data[:2]...)
	return 2, nil
}

func TestQueryHelpAndExamples(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if status := run([]string{"query", "--help"}, strings.NewReader(""), &stdout, &stderr); status != 0 || stderr.Len() != 0 || stdout.String() != usage {
		t.Fatalf("help: status=%d stdout matches=%t stderr=%q", status, stdout.String() == usage, stderr.String())
	}

	cases := []struct {
		name   string
		args   []string
		input  string
		output string
	}{
		{"cfx object", []string{"--mode", "cfx", "{enabled: .enabled}"}, "enabled = true\n", "enabled = true\n"},
		{"ini identity", []string{"--mode", "ini", "."}, "host = localhost\n", "host = localhost\n"},
		{"conf to ini", []string{"--mode", "conf", "--output", "ini", "."}, "host = localhost\n", "host = localhost\n"},
		{"cfx port", []string{"--mode", "cfx", "{port: .port}"}, "port = 8080\n", "port = 8080\n"},
		{"cfx string", []string{"--mode", "cfx", "{message: .message}"}, "message = \"ready\"\n", "message = \"ready\"\n"},
		{"cfx fallback", []string{"--mode", "cfx", "{port: (.missing // .port)}"}, "port = 8080\n", "port = 8080\n"},
		{"cfx conditional", []string{"--mode", "cfx", "{enabled: (if .enabled then true else false end)}"}, "enabled = true\n", "enabled = true\n"},
		{"cfx binding", []string{"--mode", "cfx", `{name: (.name as $n | $n)}`}, "name = \"cfx\"\n", "name = \"cfx\"\n"},
		{"cfx string predicate", []string{"--mode", "cfx", `{ok: (.name | startswith("cf"))}`}, "name = \"cfx\"\n", "ok = true\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			status := run(append([]string{"query"}, tc.args...), strings.NewReader(tc.input), &stdout, &stderr)
			if status != 0 || stdout.String() != tc.output || stderr.Len() != 0 {
				t.Fatalf("status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
			}
		})
	}

	t.Run("file auto mode", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "app.cfx")
		if err := os.WriteFile(path, []byte("port = 8080\n"), 0600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		status := run([]string{"query", "--mode", "auto", "{port: .port}", path}, strings.NewReader(""), &stdout, &stderr)
		if status != 0 || stdout.String() != "port = 8080\n" || stderr.Len() != 0 {
			t.Fatalf("status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
		}
	})

	t.Run("unbound variable", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		status := runQueryCLI([]string{"--mode", "cfx", "$x"}, strings.NewReader(""), &stdout, &stderr)
		if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: parse at byte 0 (line 1, column 1): unbound variable \"$x\"\n" {
			t.Fatalf("status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
		}
	})
}

func TestStdinAutoRejectsBeforeParsingInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "auto", "."}, strings.NewReader("this is not valid configuration syntax !!!\n"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx\n" {
		t.Fatalf("auto stdin: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestQueryFileRejectsInvalidUTF8(t *testing.T) {
	queryPath := filepath.Join(t.TempDir(), "query.txt")
	if err := os.WriteFile(queryPath, []byte{'.', 0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "cfx", "--from-file", queryPath}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfx: query file is not valid UTF-8\n" {
		t.Fatalf("invalid query encoding: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestConfigurationSecurityLikeValuesRemainData(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	if err := os.WriteFile(marker, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := "include = " + strconv.Quote(marker) + "\ncommand = " + strconv.Quote("$(touch "+marker+")") + "\nsecret = \"$CFXQ_TEST_SECRET\"\n"
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "cfx", "."}, strings.NewReader(src), &stdout, &stderr)
	if status != 0 || stderr.Len() != 0 {
		t.Fatalf("security-like values: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	doc, err := config.ParseString(stdout.String(), config.ModeCfx, config.Limits{})
	if err != nil {
		t.Fatalf("parse query output: %v", err)
	}
	values := doc.Root.Object
	if got := values["include"]; got.Kind != query.StringKind || got.String != marker {
		t.Errorf("include output = %#v, want original path %q", got, marker)
	}
	if got := values["command"]; got.Kind != query.StringKind || got.String != "$(touch "+marker+")" {
		t.Errorf("command output = %#v, want command-like text unchanged", got)
	}
	if got := values["secret"]; got.Kind != query.StringKind || got.String != "$CFXQ_TEST_SECRET" {
		t.Errorf("secret output = %#v, want literal environment-like text", got)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("marker after query = %q, %v", data, err)
	}
}

func FuzzCLIFlagCombinations(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte("--mode cfx . enabled = true"),
		[]byte("--mode auto . malformed !!!"),
		[]byte("--mode ini --output conf . host = localhost"),
		{0xff, 0x00, '-', '-', 'r'},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1024 {
			return
		}
		cut := len(data) / 2
		queryText, inputText := string(data[:cut]), string(data[cut:])
		modes := []string{"auto", "conf", "ini", "cfx"}
		outputs := []string{"auto", "conf", "ini", "cfx", "unsupported"}
		mode := modes[0]
		output := outputs[0]
		if len(data) > 0 {
			mode = modes[int(data[0])%len(modes)]
			output = outputs[int(data[len(data)-1])%len(outputs)]
		}
		args := []string{"--mode", mode, "--output", output, "--limit", "input-bytes=512", "--limit", "query-bytes=512", queryText}
		var stdout, stderr bytes.Buffer
		_ = runQueryCLI(args, strings.NewReader(inputText), &stdout, &stderr)
	})
}

func TestIdentityRetainsCfxAssertions(t *testing.T) {
	for _, q := range []string{".", "((.))"} {
		var stdout, stderr bytes.Buffer
		status := runQueryCLI([]string{"--mode", "cfx", q}, strings.NewReader("port:int = 8080\n"), &stdout, &stderr)
		if status != 0 || stdout.String() != "port:int = 8080\n" || stderr.Len() != 0 {
			t.Errorf("%s: status=%d stdout=%q stderr=%q", q, status, stdout.String(), stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	status := runQueryCLI([]string{"--mode", "cfx", "{port: .port}"}, strings.NewReader("port:int = 8080\n"), &stdout, &stderr)
	if status != 0 || stdout.String() != "port = 8080\n" {
		t.Fatalf("constructed output: %d %q %q", status, stdout.String(), stderr.String())
	}
}

func TestIdentityRetainsNestedAssertions(t *testing.T) {
	var stdout, stderr bytes.Buffer
	input := "[server]\nport:int = 8080\n"
	status := runQueryCLI([]string{"--mode", "cfx", "."}, strings.NewReader(input), &stdout, &stderr)
	if status != 0 || stderr.Len() != 0 {
		t.Fatalf("status=%d stderr=%q", status, stderr.String())
	}
	doc, err := config.ParseString(stdout.String(), config.ModeCfx, config.Limits{})
	if err != nil || doc.Assertions["server.port"] != "int" {
		t.Fatalf("output=%q document=%#v err=%v", stdout.String(), doc, err)
	}
}

func TestGuideFilterExample(t *testing.T) {
	var stdout, stderr bytes.Buffer
	input := "items = [{name = \"a\", active = true}, {name = \"b\", active = false}]\n"
	status := runQueryCLI([]string{"--mode", "cfx", `{names: ([.items[] | select(.active) | .name])}`}, strings.NewReader(input), &stdout, &stderr)
	if status != 0 || stdout.String() != "names = [\"a\"]\n" || stderr.Len() != 0 {
		t.Fatalf("status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

// corpusCase describes one committed CLI regression invocation. Input is fed on
// stdin when Stdin is set and is otherwise passed as the positional path so
// auto mode can resolve its extension.
type corpusCase struct {
	Mode      string   `json:"mode"`
	Stdin     bool     `json:"stdin"`
	Input     string   `json:"input"`
	ExtraArgs []string `json:"extra_args"`
}

// TestCLIRegressionCorpus replays the committed CLI corpus and compares
// stdout, stderr, and exit status against expected outputs captured from the baseline.
// Expected files are not regenerated here: a mismatch is a behavior change and
// must be approved before the expected outputs are updated.
func TestCLIRegressionCorpus(t *testing.T) {
	const corpusRoot = "tests/fixtures/regression"
	entries, err := os.ReadDir(corpusRoot)
	if err != nil {
		t.Fatalf("read corpus %s: %v", corpusRoot, err)
	}
	ran := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		ran++
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(corpusRoot, name)
			read := func(file string) []byte {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil {
					t.Fatalf("read %s: %v", file, err)
				}
				return data
			}
			var meta corpusCase
			if err := json.Unmarshal(read("case.json"), &meta); err != nil {
				t.Fatalf("decode case.json: %v", err)
			}
			if meta.Input == "" {
				t.Fatal("case.json must name an input file")
			}
			wantStatus, err := strconv.Atoi(strings.TrimSpace(string(read("status.expected"))))
			if err != nil {
				t.Fatalf("parse status.expected: %v", err)
			}
			args := []string{"query"}
			if meta.Mode != "" {
				args = append(args, "--mode", meta.Mode)
			}
			args = append(args, meta.ExtraArgs...)
			args = append(args, string(read("query")))
			if !meta.Stdin {
				args = append(args, filepath.Join(dir, meta.Input))
			}
			var stdout, stderr bytes.Buffer
			status := run(args, bytes.NewReader(read(meta.Input)), &stdout, &stderr)
			wantStdout := string(read("stdout.expected"))
			wantStderr := string(read("stderr.expected"))
			if status != wantStatus || stdout.String() != wantStdout || stderr.String() != wantStderr {
				t.Fatalf("args %q: got status=%d stdout=%q stderr=%q; want status=%d stdout=%q stderr=%q",
					args, status, stdout.String(), stderr.String(), wantStatus, wantStdout, wantStderr)
			}
		})
	}
	if ran == 0 {
		t.Fatalf("no corpus cases found under %s", corpusRoot)
	}
}
