package config

import (
	"fmt"
	"strings"
	"testing"
)

// benchmarkLimits keeps every generated fixture well inside the CFX resource
// limits so the benchmarks measure parse/adapt and encode work only.
var benchmarkLimits = Limits{
	MaxInputBytes:    8 << 20,
	MaxNestingDepth:  512,
	MaxTotalValues:   1 << 20,
	MaxTableEntries:  1 << 20,
	MaxArrayElements: 1 << 20,
	MaxStringBytes:   1 << 20,
	MaxKeyBytes:      1 << 20,
	MaxOutputBytes:   8 << 20,
}

type benchCase struct {
	shape  string
	mode   Mode
	source string
}

func smallSource(mode Mode) string {
	if mode == ModeCfx {
		return "host = \"localhost\"\n" +
			"port = 8080\n" +
			"enabled = true\n" +
			"items = [1, 2, 3]\n" +
			"[server]\n" +
			"name = \"app\"\n"
	}
	return "host = localhost\n" +
		"port = 8080\n" +
		"[server]\n" +
		"name = app\n"
}

// benchString renders a generated string value, quoting it for CFX where
// string values must be quoted.
func benchString(mode Mode, i int) string {
	value := fmt.Sprintf("value%04d", i)
	if mode == ModeCfx {
		return fmt.Sprintf("%q", value)
	}
	return value
}

func largeSource(mode Mode) string {
	const entries = 1200
	const sectionEntries = 600
	var b strings.Builder
	for i := 0; i < entries; i++ {
		fmt.Fprintf(&b, "key%04d = %s\n", i, benchString(mode, i))
	}
	b.WriteString("[server]\n")
	for i := 0; i < sectionEntries; i++ {
		fmt.Fprintf(&b, "opt%04d = %s\n", i, benchString(mode, i))
	}
	if mode == ModeCfx {
		b.WriteString("[server.nested]\n")
		b.WriteString("flag = true\n")
	}
	return b.String()
}

func deepSource(depth int) string {
	parts := make([]string, depth)
	for i := range parts {
		parts[i] = fmt.Sprintf("level%d", i)
	}
	return "[" + strings.Join(parts, ".") + "]\nleaf = \"value\"\n"
}

func wideSource(mode Mode, width int) string {
	var b strings.Builder
	for i := 0; i < width; i++ {
		fmt.Fprintf(&b, "wide%04d = %s\n", i, benchString(mode, i))
	}
	if mode == ModeCfx {
		b.WriteString("items = [")
		for i := 0; i < width; i++ {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%d", i)
		}
		b.WriteString("]\n")
	}
	return b.String()
}

// benchCases returns deterministic fixtures ordered by shape. Deep documents
// use CFX only because CONF and INI reject nested sections during adaptation.
func benchCases() []benchCase {
	cases := make([]benchCase, 0, 11)
	for _, mode := range []Mode{ModeConf, ModeIni, ModeCfx} {
		cases = append(cases, benchCase{shape: "small", mode: mode, source: smallSource(mode)})
	}
	for _, mode := range []Mode{ModeConf, ModeIni, ModeCfx} {
		cases = append(cases, benchCase{shape: "large", mode: mode, source: largeSource(mode)})
	}
	cases = append(cases, benchCase{shape: "deep", mode: ModeCfx, source: deepSource(64)})
	for _, mode := range []Mode{ModeConf, ModeIni, ModeCfx} {
		cases = append(cases, benchCase{shape: "wide", mode: mode, source: wideSource(mode, 2000)})
	}
	return cases
}

func outputForMode(mode Mode) OutputFormat {
	switch mode {
	case ModeConf:
		return OutputConf
	case ModeIni:
		return OutputIni
	default:
		return OutputCfx
	}
}

// BenchmarkParseAdapt measures parsing and adapting one document. Canonical
// encoding is measured separately by BenchmarkEncodeCanonical.
func BenchmarkParseAdapt(b *testing.B) {
	for _, tc := range benchCases() {
		tc := tc
		b.Run(tc.shape+"/"+tc.mode.String(), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.source)))
			for i := 0; i < b.N; i++ {
				if _, err := ParseString(tc.source, tc.mode, benchmarkLimits); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncodeCanonical measures canonical encoding of an already parsed
// document, so parse and adapt work is excluded from the loop.
func BenchmarkEncodeCanonical(b *testing.B) {
	for _, tc := range benchCases() {
		tc := tc
		b.Run(tc.shape+"/"+tc.mode.String(), func(b *testing.B) {
			doc, err := ParseString(tc.source, tc.mode, benchmarkLimits)
			if err != nil {
				b.Fatal(err)
			}
			format := outputForMode(tc.mode)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := EncodeDocument(doc, format, benchmarkLimits); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
