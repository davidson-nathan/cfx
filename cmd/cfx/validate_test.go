package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValidateModesAndFiles(t *testing.T) {
	for _, tc := range []struct {
		mode, ext, input string
	}{
		{"conf", ".conf", "host = localhost\n"},
		{"ini", ".ini", "[server]\nport = 8080\n"},
		{"cfx", ".cfx", "port:int = 8080\n"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "app"+strings.ToUpper(tc.ext))
			if err := os.WriteFile(path, []byte(tc.input), 0600); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{
				{"validate", path},
				{"validate", "--mode", tc.mode, "-"},
				{"validate", "-m", tc.mode},
			} {
				var out, errout bytes.Buffer
				if status := run(args, strings.NewReader(tc.input), &out, &errout); status != 0 || out.Len() != 0 || errout.Len() != 0 {
					t.Fatalf("%v: status=%d stdout=%q stderr=%q", args, status, out.String(), errout.String())
				}
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != tc.input {
				t.Fatalf("file changed: %q, %v", data, err)
			}
			var out, errout bytes.Buffer
			if status := run([]string{"validate", "--json", path}, nil, &out, &errout); status != 0 || errout.Len() != 0 {
				t.Fatalf("JSON success: %d %q %q", status, out.String(), errout.String())
			}
			var result validationResult
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || !result.Valid || result.Path != path || result.Mode != tc.mode || result.Diagnostics == nil || len(result.Diagnostics) != 0 {
				t.Fatalf("JSON result: %s, %v", out.String(), err)
			}
		})
	}
}

func TestValidateDiagnostics(t *testing.T) {
	input := "root = { \"é\" = 1, \"é\" = 2 }\n"
	var out, errout bytes.Buffer
	status := run([]string{"validate", "--mode", "cfx", "--json"}, strings.NewReader(input), &out, &errout)
	var result validationResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if status != 1 || errout.Len() != 0 || result.Valid || result.Path != "-" || result.Mode != "cfx" || len(result.Diagnostics) != 1 {
		t.Fatalf("status=%d result=%+v stderr=%q", status, result, errout.String())
	}
	d := result.Diagnostics[0]
	first := strings.Index(input, "\"é\"")
	last := strings.LastIndex(input, "\"é\"")
	if d.Category != "duplicate-key" || d.Position == nil || d.Position.Offset != last ||
		d.Position.Line != 1 || d.Position.Column != len([]rune(input[:last]))+1 ||
		len(d.Related) != 1 || d.Related[0].Offset != first {
		t.Fatalf("diagnostic=%+v position=%+v related=%+v", d, d.Position, d.Related)
	}
	out.Reset()
	errout.Reset()
	status = run([]string{"validate", "--mode", "cfx"}, strings.NewReader(input), &out, &errout)
	if status != 1 || out.Len() != 0 || !strings.Contains(errout.String(), "duplicate-key") || !strings.Contains(errout.String(), "previous declaration") {
		t.Fatalf("text diagnostic: %d %q %q", status, out.String(), errout.String())
	}
}

func TestValidateMalformedInEachMode(t *testing.T) {
	for _, mode := range []string{"conf", "ini", "cfx"} {
		t.Run(mode, func(t *testing.T) {
			var out, errout bytes.Buffer
			input := "key = \"first\"\nkey = \"second\"\n"
			status := run([]string{"validate", "--mode", mode, "--json"}, strings.NewReader(input), &out, &errout)
			var result validationResult
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if status != 1 || result.Valid || len(result.Diagnostics) != 1 || result.Diagnostics[0].Category != "duplicate-key" ||
				result.Diagnostics[0].Position == nil || len(result.Diagnostics[0].Related) != 1 || errout.Len() != 0 {
				t.Fatalf("status=%d result=%+v stderr=%q", status, result, errout.String())
			}
		})
	}
}

func TestValidationMessageBound(t *testing.T) {
	for _, n := range []int{maxValidationMessageRunes - 1, maxValidationMessageRunes, maxValidationMessageRunes + 1} {
		message := strings.Repeat("界", n)
		got := boundValidationMessage(message)
		if n <= maxValidationMessageRunes && got != message {
			t.Fatalf("short message changed at %d runes", n)
		}
		if n > maxValidationMessageRunes && (!strings.HasSuffix(got, "…") || utf8.RuneCountInString(got) != maxValidationMessageRunes || !utf8.ValidString(got)) {
			t.Fatalf("invalid truncated message at %d runes", n)
		}
	}
	key := strings.Repeat("a", 70000)
	var out, errout bytes.Buffer
	status := run([]string{"validate", "--mode", "cfx", "--json"}, strings.NewReader(key+"=1\n"+key+"=2\n"), &out, &errout)
	var result validationResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if status != 1 || result.Valid || len(result.Diagnostics) != 1 || errout.Len() != 0 {
		t.Fatalf("status=%d result valid=%v diagnostics=%d stderr=%q", status, result.Valid, len(result.Diagnostics), errout.String())
	}
	d := result.Diagnostics[0]
	if d.Category != "duplicate-key" || d.Position == nil || d.Position.Line != 2 || len(d.Related) != 1 ||
		utf8.RuneCountInString(d.Message) > maxValidationMessageRunes || !strings.HasSuffix(d.Message, "…") {
		t.Fatalf("unexpected diagnostic metadata: category=%s position=%+v related=%+v", d.Category, d.Position, d.Related)
	}
}

func TestValidateFailures(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.cfx")
	for _, tc := range []struct {
		name           string
		args           []string
		input          io.Reader
		category, mode string
	}{
		{"missing", []string{missing}, nil, "io-failure", "cfx"},
		{"extension", []string{"unknown.txt"}, nil, "unsupported-extension", ""},
		{"limit", []string{"--mode", "cfx", "--limit", "input-bytes=2"}, strings.NewReader("abc"), "resource-limit", "cfx"},
		{"utf8", []string{"--mode", "cfx"}, bytes.NewReader([]byte{'a', '=', 0xff}), "invalid-utf8", "cfx"},
		{"syntax", []string{"--mode", "cfx"}, strings.NewReader("a = [\n"), "unexpected-token", "cfx"},
		{"reader", []string{"--mode", "ini"}, brokenReader{}, "io-failure", "ini"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errout bytes.Buffer
			status := run(append([]string{"validate", "--json"}, tc.args...), tc.input, &out, &errout)
			var result validationResult
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatalf("JSON %q: %v", out.String(), err)
			}
			if status != 1 || errout.Len() != 0 || result.Valid || result.Mode != tc.mode || len(result.Diagnostics) != 1 || result.Diagnostics[0].Category != tc.category {
				t.Fatalf("status=%d result=%+v stderr=%q", status, result, errout.String())
			}
		})
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("reader failed") }

func TestValidateUsageAndOutputFailure(t *testing.T) {
	for _, args := range [][]string{
		{}, {"-"}, {"--mode", "auto"}, {"--mode", "bad"}, {"--mode"},
		{"--mode", "cfx", "-m", "ini"}, {"--json", "--json"},
		{"--json=true"}, {"--limit", "query-bytes=2"},
		{"--limit", "input-bytes=0"}, {"--limit", "input-bytes=2", "--limit", "input-bytes=3"},
		{"missing.cfx", "extra.cfx"}, {"--output", "cfx"}, {"--null-input"},
	} {
		var out, errout bytes.Buffer
		status := run(append([]string{"validate"}, args...), brokenReader{}, &out, &errout)
		if status != 2 || out.Len() != 0 || errout.Len() == 0 {
			t.Errorf("%v: status=%d stdout=%q stderr=%q", args, status, out.String(), errout.String())
		}
	}
	var out, errout bytes.Buffer
	if status := run([]string{"validate", "--help"}, nil, &out, &errout); status != 0 || out.String() != validateUsage || errout.Len() != 0 {
		t.Fatalf("help: %d %q %q", status, out.String(), errout.String())
	}
	errout.Reset()
	if status := run([]string{"validate", "--mode", "cfx", "--json"}, strings.NewReader("a = 1"), &failingWriter{}, &errout); status != 1 || !strings.Contains(errout.String(), "output error") {
		t.Fatalf("writer: %d %q", status, errout.String())
	}
}

func TestValidateDispatchPreservesQueries(t *testing.T) {
	// Options before the query and an explicit -- both keep query parsing.
	for _, args := range [][]string{{"--mode", "cfx", "validate"}, {"--mode", "cfx", "--", "validate"}} {
		var out, errout bytes.Buffer
		status := run(args, strings.NewReader("a = 1"), &out, &errout)
		if status != 2 || strings.Contains(errout.String(), validateUsage) || errout.Len() == 0 {
			t.Fatalf("%v: %d %q %q", args, status, out.String(), errout.String())
		}
	}
	var out, errout bytes.Buffer
	if status := run([]string{"--version"}, nil, &out, &errout); status != 0 || !strings.HasPrefix(out.String(), "cfx ") || errout.Len() != 0 {
		t.Fatalf("version: %d %q %q", status, out.String(), errout.String())
	}
}
