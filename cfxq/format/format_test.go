package format

import (
	"bytes"
	"testing"

	"github.com/nathansandev/cfx/cfxq/internal/formatfixtures"
	cfx "github.com/nathansandev/cfx/go"
)

func TestGolden(t *testing.T) {
	cases, err := formatfixtures.Read("../../tests/fixtures/format")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		mode := map[string]cfx.Mode{"conf": cfx.ModeConf, "ini": cfx.ModeIni, "cfx": cfx.ModeCfx}[tc.Mode]
		opts := cfx.Options{Mode: mode}
		got, err := Format(tc.Source, opts)
		if err != nil || !bytes.Equal(got, tc.Want) {
			t.Errorf("%s: got %q, %v want %q", tc.Name, got, err, tc.Want)
			continue
		}
		twice, err := Format(got, opts)
		if err != nil || string(twice) != string(got) {
			t.Errorf("not idempotent: %q %v", twice, err)
		}
	}
	if out, err := Format([]byte("a = ["), cfx.Options{Mode: cfx.ModeCfx}); err == nil || out != nil {
		t.Fatal("accepted invalid input")
	}
	if out, err := Format([]byte("a=1"), cfx.Options{Mode: cfx.ModeCfx, MaxOutputBytes: 3}); err == nil || out != nil {
		t.Fatal("ignored output limit")
	}
}
