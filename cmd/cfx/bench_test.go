package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Sinks keep benchmark results observable so the compiler cannot discard the
// measured invocation.
var (
	benchmarkStatus      int
	benchmarkOutputBytes int
)

// benchmarkCLIDocument builds a deterministic CFX document with count scalar
// assignments, one typed assertion, and an inline item array for filtering.
func benchmarkCLIDocument(count int) string {
	var b strings.Builder
	b.WriteString("port:int = 8080\n")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&b, "key%d = %d\n", i, i)
	}
	b.WriteString("items = [")
	for i := 0; i < count; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "{name = \"item-%03d\", active = %t}", i, i%2 == 0)
	}
	b.WriteString("]\n")
	return b.String()
}

// invokeQueryCLI runs one query invocation and returns its exit status and
// stdout length.
func invokeQueryCLI(args []string, stdin string) (int, int) {
	var stdout, stderr bytes.Buffer
	status := runQueryCLI(args, strings.NewReader(stdin), &stdout, &stderr)
	return status, stdout.Len()
}

// benchmarkQueryCLI warms up one invocation to check the expected outcome, then
// measures repeated invocations with fresh output buffers.
func benchmarkQueryCLI(b *testing.B, args []string, stdin string, wantStatus int, wantStderr string) {
	b.Helper()
	var stdout, stderr bytes.Buffer
	if status := runQueryCLI(args, strings.NewReader(stdin), &stdout, &stderr); status != wantStatus || !strings.Contains(stderr.String(), wantStderr) {
		b.Fatalf("warmup: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchmarkStatus, benchmarkOutputBytes = invokeQueryCLI(args, stdin)
	}
}

func BenchmarkCLIWorkloads(b *testing.B) {
	document := benchmarkCLIDocument(128)
	path := filepath.Join(b.TempDir(), "workload.cfx")
	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		b.Fatal(err)
	}

	b.Run("file-identity", func(b *testing.B) {
		benchmarkQueryCLI(b, []string{"--mode", "auto", ".", path}, "", 0, "")
	})
	b.Run("stdin-filter", func(b *testing.B) {
		benchmarkQueryCLI(b, []string{"--mode", "cfx", "{names: ([.items[] | select(.active) | .name])}"}, document, 0, "")
	})
	b.Run("many-results", func(b *testing.B) {
		benchmarkQueryCLI(b, []string{"--mode", "cfx", ".items[] | {name: .name}"}, document, 0, "")
	})
	b.Run("invalid-input", func(b *testing.B) {
		benchmarkQueryCLI(b, []string{"--mode", "cfx", "."}, "key = [1, 2\n", 1, "")
	})
	b.Run("limit-exceeded", func(b *testing.B) {
		benchmarkQueryCLI(b, []string{"--mode", "cfx", "--limit", "output-bytes=64", ".items[] | {name: .name}"}, document, 1, "output byte limit exceeded")
	})
}
