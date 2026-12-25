package config

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"

	"github.com/davidson-nathan/cfx/cmd/cfx/query"
	cfx "github.com/davidson-nathan/cfx/go"
)

func TestAdaptConfStringsAndSections(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"host": cfx.String{S: "localhost"},
			"port": cfx.String{S: "8080"},
			"server": cfx.TableValue{T: cfx.Table{
				"name": cfx.String{S: "app"},
			}},
		},
	}
	adapted, err := Adapt(doc, ModeConf)
	if err != nil {
		t.Fatal(err)
	}
	if adapted.Mode != ModeConf {
		t.Fatalf("mode = %s", adapted.Mode)
	}
	root := adapted.Root
	if root.Kind != query.ObjectKind {
		t.Fatalf("root kind = %s", root.TypeName())
	}
	if got := root.Object["host"]; got.Kind != query.StringKind || got.String != "localhost" {
		t.Fatalf("host = %#v", got)
	}
	if got := root.Object["port"]; got.Kind != query.StringKind || got.String != "8080" {
		t.Fatalf("port = %#v (must remain string)", got)
	}
	section := root.Object["server"]
	if section.Kind != query.ObjectKind {
		t.Fatalf("server = %#v", section)
	}
	if got := section.Object["name"]; got.String != "app" {
		t.Fatalf("server.name = %#v", got)
	}
	keys := query.Keys(root)
	wantKeys := []string{"host", "port", "server"}
	if len(keys) != len(wantKeys) {
		t.Fatalf("keys = %v", keys)
	}
	for i := range wantKeys {
		if keys[i] != wantKeys[i] {
			t.Fatalf("keys = %v, want %v", keys, wantKeys)
		}
	}
	if adapted.Assertions != nil {
		t.Fatalf("CONF assertions = %#v", adapted.Assertions)
	}
}

func TestAdaptIniNestedSection(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"name": cfx.String{S: "demo"},
			"server": cfx.TableValue{T: cfx.Table{
				"host": cfx.String{S: "localhost"},
			}},
		},
	}
	adapted, err := Adapt(doc, ModeIni)
	if err != nil {
		t.Fatal(err)
	}
	server := adapted.Root.Object["server"]
	if server.Object["host"].String != "localhost" {
		t.Fatalf("ini section = %#v", server)
	}
	if !adapted.Mode.NestedPathAllowed() {
		t.Fatal("INI nested paths must be allowed")
	}
}

func TestAdaptCfxTypedValuesAndAssertions(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"count":   cfx.Int{I: -42},
			"ratio":   cfx.Float{F: 1.5},
			"enabled": cfx.Bool{B: true},
			"nothing": cfx.Null{},
			"items":   cfx.Array{V: []cfx.Value{cfx.Int{I: 1}, cfx.Int{I: 2}}},
			"settings": cfx.TableValue{T: cfx.Table{
				"debug": cfx.Bool{B: true},
			}},
		},
		Assertions: map[string]string{
			"count": "int",
		},
	}
	adapted, err := Adapt(doc, ModeCfx)
	if err != nil {
		t.Fatal(err)
	}
	root := adapted.Root.Object
	if n := root["count"]; !n.Number.Integer || n.Number.Int != -42 {
		t.Fatalf("count = %#v", n)
	}
	if n := root["ratio"]; n.Number.Integer || n.Number.Float != 1.5 {
		t.Fatalf("ratio = %#v", n)
	}
	if !root["enabled"].Bool {
		t.Fatal("enabled")
	}
	if root["nothing"].Kind != query.NullKind {
		t.Fatal("null")
	}
	if len(root["items"].Array) != 2 || root["items"].Array[0].Number.Int != 1 {
		t.Fatalf("items = %#v", root["items"])
	}
	if !root["settings"].Object["debug"].Bool {
		t.Fatal("settings.debug")
	}
	// Assertions stay out of the logical object.
	if _, ok := root["count:int"]; ok {
		t.Fatal("assertion leaked into object keys")
	}
	if adapted.Assertions["count"] != "int" {
		t.Fatalf("assertions = %#v", adapted.Assertions)
	}
}

func TestAdaptConfRejectsTypedValues(t *testing.T) {
	doc := &cfx.Config{Root: cfx.Table{"n": cfx.Int{I: 1}}}
	_, err := Adapt(doc, ModeConf)
	e, ok := AsError(err)
	if !ok || e.Kind != KindValidation {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(e.Message, "integer") {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestAdaptConfRejectsNestedSections(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"a": cfx.TableValue{T: cfx.Table{
				"b": cfx.TableValue{T: cfx.Table{
					"c": cfx.String{S: "x"},
				}},
			}},
		},
	}
	_, err := Adapt(doc, ModeConf)
	if err == nil {
		t.Fatal("expected nested section error")
	}
}

func TestAdaptConfRejectsAssertions(t *testing.T) {
	doc := &cfx.Config{
		Root:       cfx.Table{"a": cfx.String{S: "b"}},
		Assertions: map[string]string{"a": "string"},
	}
	_, err := Adapt(doc, ModeConf)
	if err == nil {
		t.Fatal("expected assertion validation error")
	}
}

func TestAdaptRejectsNonFiniteFloat(t *testing.T) {
	doc := &cfx.Config{Root: cfx.Table{"x": cfx.Float{F: math.NaN()}}}
	_, err := Adapt(doc, ModeCfx)
	if err == nil {
		t.Fatal("expected non-finite error")
	}
}

func TestExportRoundTripObject(t *testing.T) {
	v := query.Object(map[string]query.Value{
		"name": query.String("demo"),
		"n":    query.Integer(3),
		"flag": query.Boolean(true),
		"arr":  query.Array(query.Integer(1), query.String("x")),
		"sub": query.Object(map[string]query.Value{
			"k": query.Null(),
		}),
	})
	doc, err := Export(v, map[string]string{"n": "int"})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := doc.Root.GetString("name"); !ok || got != "demo" {
		t.Fatalf("name = %q, %v", got, ok)
	}
	if got, ok := doc.Root.GetInt("n"); !ok || got != 3 {
		t.Fatalf("n = %d, %v", got, ok)
	}
	if doc.Assertions["n"] != "int" {
		t.Fatalf("assertions = %#v", doc.Assertions)
	}
	_, err = Export(query.Integer(1), nil)
	if err == nil {
		t.Fatal("scalar export must fail")
	}
}

func TestAdaptDeepAndWide(t *testing.T) {
	t.Run("deepParseLimit", func(t *testing.T) {
		const depth = 8
		atLimit := "v = " + strings.Repeat("[", depth) + `"x"` + strings.Repeat("]", depth) + "\n"
		if _, err := ParseString(atLimit, ModeCfx, Limits{MaxNestingDepth: depth}); err != nil {
			t.Fatalf("depth %d at limit: %v", depth, err)
		}
		pastLimit := "v = " + strings.Repeat("[", depth+1) + `"x"` + strings.Repeat("]", depth+1) + "\n"
		if _, err := ParseString(pastLimit, ModeCfx, Limits{MaxNestingDepth: depth}); err == nil {
			t.Fatalf("depth %d must exceed limit %d", depth+1, depth)
		}
	})

	t.Run("adaptSectionDepth", func(t *testing.T) {
		oneLevel := &cfx.Config{Root: cfx.Table{
			"section": cfx.TableValue{T: cfx.Table{"key": cfx.String{S: "value"}}},
		}}
		for _, mode := range []Mode{ModeConf, ModeIni} {
			if _, err := Adapt(oneLevel, mode); err != nil {
				t.Fatalf("%s must accept one section level: %v", mode, err)
			}
		}
		twoLevels := &cfx.Config{Root: cfx.Table{
			"section": cfx.TableValue{T: cfx.Table{
				"nested": cfx.TableValue{T: cfx.Table{"key": cfx.String{S: "value"}}},
			}},
		}}
		for _, mode := range []Mode{ModeConf, ModeIni} {
			if _, err := Adapt(twoLevels, mode); err == nil {
				t.Fatalf("%s must reject nested sections", mode)
			}
		}
		if _, err := Adapt(twoLevels, ModeCfx); err != nil {
			t.Fatalf("CFX must accept nested tables: %v", err)
		}
	})

	t.Run("wideDeterministicKeys", func(t *testing.T) {
		const width = 512
		table := make(cfx.Table, width)
		for i := 0; i < width; i++ {
			table[fmt.Sprintf("key%04d", i)] = cfx.String{S: fmt.Sprintf("value%04d", i)}
		}
		adapted, err := Adapt(&cfx.Config{Root: table}, ModeCfx)
		if err != nil {
			t.Fatal(err)
		}
		keys := query.Keys(adapted.Root)
		if len(keys) != width {
			t.Fatalf("keys = %d, want %d", len(keys), width)
		}
		if !sort.StringsAreSorted(keys) {
			t.Fatalf("keys are not sorted: %v", keys[:4])
		}
		for i := 0; i < 100; i++ {
			if got := query.Keys(adapted.Root); !equalStringSlices(got, keys) {
				t.Fatalf("key order changed on call %d", i)
			}
		}
		reversed := make(map[string]query.Value, width)
		for i := width - 1; i >= 0; i-- {
			key := fmt.Sprintf("key%04d", i)
			reversed[key] = adapted.Root.Object[key]
		}
		if !query.Equal(adapted.Root, query.Object(reversed)) {
			t.Fatal("equality must ignore map insertion order")
		}
		encoded, err := EncodeDocument(adapted, OutputCfx, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			again, err := EncodeDocument(adapted, OutputCfx, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if string(again) != string(encoded) {
				t.Fatalf("canonical encoding changed on run %d", i)
			}
		}
	})

	t.Run("unicodeKeysAndValues", func(t *testing.T) {
		doc := &cfx.Config{Root: cfx.Table{
			"alpha": cfx.String{S: "plain"},
			"é":     cfx.String{S: "e\u0301"},
			"ключ":  cfx.String{S: "значение"},
			"emoji": cfx.String{S: "\U0001F600"},
		}}
		adapted, err := Adapt(doc, ModeCfx)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"alpha", "emoji", "é", "ключ"}
		sort.Strings(want)
		if got := query.Keys(adapted.Root); !equalStringSlices(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
		encoded, err := EncodeDocument(adapted, OutputCfx, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		roundTrip, err := ParseBytes(encoded, ModeCfx, Limits{})
		if err != nil {
			t.Fatalf("unicode output did not parse: %v; output=%q", err, encoded)
		}
		if !query.Equal(adapted.Root, roundTrip.Root) {
			t.Fatalf("unicode value changed: before=%#v after=%#v", adapted.Root, roundTrip.Root)
		}
	})

	t.Run("numericBoundaries", func(t *testing.T) {
		inexact := 0.1 + 0.2
		negativeZero := math.Copysign(0, -1)
		doc := &cfx.Config{Root: cfx.Table{
			"max":     cfx.Int{I: math.MaxInt64},
			"min":     cfx.Int{I: math.MinInt64},
			"inexact": cfx.Float{F: inexact},
			"negzero": cfx.Float{F: negativeZero},
		}}
		adapted, err := Adapt(doc, ModeCfx)
		if err != nil {
			t.Fatal(err)
		}
		if n := adapted.Root.Object["max"]; !n.Number.Integer || n.Number.Int != math.MaxInt64 {
			t.Fatalf("max = %#v", n)
		}
		if n := adapted.Root.Object["min"]; !n.Number.Integer || n.Number.Int != math.MinInt64 {
			t.Fatalf("min = %#v", n)
		}
		encoded, err := EncodeDocument(adapted, OutputCfx, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		roundTrip, err := ParseBytes(encoded, ModeCfx, Limits{})
		if err != nil {
			t.Fatalf("numeric output did not parse: %v; output=%q", err, encoded)
		}
		root := roundTrip.Root.Object
		if n := root["max"]; !n.Number.Integer || n.Number.Int != math.MaxInt64 {
			t.Fatalf("round-trip max = %#v", n)
		}
		if n := root["min"]; !n.Number.Integer || n.Number.Int != math.MinInt64 {
			t.Fatalf("round-trip min = %#v", n)
		}
		if n := root["inexact"]; n.Number.Integer || n.Number.Float != inexact {
			t.Fatalf("round-trip inexact = %#v, want %v", n, inexact)
		}
		if n := root["negzero"]; n.Number.Integer || !math.Signbit(n.Number.Float) {
			t.Fatalf("round-trip negzero lost its sign: %#v", n)
		}
	})

	t.Run("resourceLimitEdges", func(t *testing.T) {
		src := []byte("a = 1\nb = 2\n")
		exactInput := int64(len(src))
		if _, err := ParseBytes(src, ModeCfx, Limits{MaxInputBytes: exactInput}); err != nil {
			t.Fatalf("input at limit: %v", err)
		}
		if _, err := ParseBytes(src, ModeCfx, Limits{MaxInputBytes: exactInput - 1}); err == nil {
			t.Fatal("input one byte over limit must fail")
		}

		stringSrc := []byte("a = \"abcd\"\n")
		if _, err := ParseBytes(stringSrc, ModeCfx, Limits{MaxStringBytes: 4}); err != nil {
			t.Fatalf("string at limit: %v", err)
		}
		if _, err := ParseBytes(stringSrc, ModeCfx, Limits{MaxStringBytes: 3}); err == nil {
			t.Fatal("string one byte over limit must fail")
		}

		if _, err := ParseBytes(src, ModeConf, Limits{MaxTotalValues: 2, MaxTableEntries: 2}); err != nil {
			t.Fatalf("total values at limit: %v", err)
		}
		if _, err := ParseBytes(src, ModeConf, Limits{MaxTotalValues: 1, MaxTableEntries: 2}); err == nil {
			t.Fatal("total values one over limit must fail")
		}
		if _, err := ParseBytes(src, ModeConf, Limits{MaxTotalValues: 2, MaxTableEntries: 1}); err == nil {
			t.Fatal("table entries one over limit must fail")
		}
	})
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
