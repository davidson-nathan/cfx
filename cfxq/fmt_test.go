package main

import (
	"bytes"
	"github.com/nathansandev/cfx/cfxq/internal/formatfixtures"
	"strings"
	"testing"
)

func TestFmtGolden(t *testing.T) {
	cases, err := formatfixtures.Read("../tests/fixtures/format")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		for _, check := range []bool{false, true} {
			args := []string{"fmt", "--mode", tc.Mode}
			if check {
				args = append(args, "--check")
			}
			var out, stderr bytes.Buffer
			status := run(args, bytes.NewReader(tc.Source), &out, &stderr)
			if check {
				want := 0
				if !bytes.Equal(tc.Source, tc.Want) {
					want = 1
				}
				if status != want || out.Len() != 0 || stderr.Len() != 0 {
					t.Errorf("check: %d %q %q", status, out.String(), stderr.String())
				}
			} else if status != 0 || !bytes.Equal(out.Bytes(), tc.Want) || stderr.Len() != 0 {
				t.Errorf("fmt: %d %q %q", status, out.String(), stderr.String())
			}
		}
	}
	for _, args := range [][]string{{"fmt"}, {"fmt", "--mode", "bad"}, {"fmt", "a.cfx", "b.cfx"}, {"fmt", "--mode", "cfx", "--limit", "input-bytes=1"}} {
		var out, stderr bytes.Buffer
		if status := run(args, strings.NewReader("a=1"), &out, &stderr); status != 2 || out.Len() != 0 {
			t.Errorf("%v: %d %q", args, status, out.String())
		}
	}
}
