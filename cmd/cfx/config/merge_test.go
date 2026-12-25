package config

import (
	"math"
	"strings"
	"testing"

	"github.com/davidson-nathan/cfx/cmd/cfx/query"
)

func mergeDoc(root query.Value, assertions map[string]string) *Document {
	return &Document{Root: root, Assertions: assertions}
}

func TestMergeNestedAndUnchangedInputs(t *testing.T) {
	left := mergeDoc(query.Object(map[string]query.Value{
		"nested": query.Object(map[string]query.Value{"a": query.Integer(1)}),
	}), nil)
	right := mergeDoc(query.Object(map[string]query.Value{
		"nested": query.Object(map[string]query.Value{"b": query.Integer(2)}),
	}), nil)
	leftBefore := left.Root.Object["nested"].Object["a"]
	encoded, err := Merge([]MergeInput{{Path: "a.cfx", Document: left, Bytes: 1}, {Path: "b.cfx", Document: right, Bytes: 1}}, MergeLast, OutputCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !equalValue(left.Root.Object["nested"].Object["a"], leftBefore) || len(left.Root.Object["nested"].Object) != 1 {
		t.Fatal("merge mutated input document")
	}
	parsed, err := ParseBytes(encoded, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Root.Object["nested"].Object["a"].Number.Int != 1 || parsed.Root.Object["nested"].Object["b"].Number.Int != 2 {
		t.Fatalf("merged root = %#v", parsed.Root)
	}
}

func TestMergeConflictPoliciesAndTypeSensitiveEquality(t *testing.T) {
	parseValue := func(text string) query.Value {
		t.Helper()
		doc, err := ParseBytes([]byte(text), ModeCfx, Limits{})
		if err != nil {
			t.Fatalf("parse %q: %v", text, err)
		}
		return doc.Root.Object["value"]
	}
	negativeZero := parseValue("value = -0.0\n")
	positiveZero := parseValue("value = 0.0\n")

	for _, tc := range []struct {
		name   string
		a, b   query.Value
		policy MergeConflictPolicy
		fail   bool
		check  func(*testing.T, query.Value)
	}{
		{"equal last", query.Integer(1), query.Integer(1), MergeLast, false, nil},
		{"equal error", query.Integer(1), query.Integer(1), MergeError, false, nil},
		{"unequal last", query.Integer(1), query.Integer(2), MergeLast, false, nil},
		{"unequal error", query.Integer(1), query.Integer(2), MergeError, true, nil},
		{"integer float", query.Integer(1), query.Float(1), MergeError, true, nil},
		{"signed zero last", negativeZero, positiveZero, MergeLast, false, func(t *testing.T, merged query.Value) {
			t.Helper()
			if merged.Kind != query.NumberKind || merged.Number.Integer || math.Float64bits(merged.Number.Float) != math.Float64bits(0) {
				t.Fatalf("merged value = %#v, want +0.0", merged)
			}
		}},
		{"signed zero error", negativeZero, positiveZero, MergeError, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs := []MergeInput{{Path: "first.cfx", Document: mergeDoc(query.Object(map[string]query.Value{"value": tc.a}), nil)}, {Path: "second.cfx", Document: mergeDoc(query.Object(map[string]query.Value{"value": tc.b}), nil)}}
			encoded, err := Merge(inputs, tc.policy, OutputCfx, Limits{})
			if (err != nil) != tc.fail {
				t.Fatalf("Merge error = %v, want failure %v", err, tc.fail)
			}
			if tc.fail || tc.check == nil {
				return
			}
			parsed, err := ParseBytes(encoded, ModeCfx, Limits{})
			if err != nil {
				t.Fatalf("parse merged output: %v", err)
			}
			tc.check(t, parsed.Root.Object["value"])
		})
	}
}

func TestMergeReplacementAndAssertionPrecedence(t *testing.T) {
	left := mergeDoc(query.Object(map[string]query.Value{"item": query.Object(map[string]query.Value{"old": query.Integer(1)})}), map[string]string{"item.old": "int"})
	right := mergeDoc(query.Object(map[string]query.Value{"item": query.Integer(4)}), map[string]string{"item": "int"})
	encoded, err := Merge([]MergeInput{{Path: "one.cfx", Document: left}, {Path: "two.cfx", Document: right}}, MergeLast, OutputCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseBytes(encoded, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Assertions) != 1 || parsed.Assertions["item"] != "int" {
		t.Fatalf("assertions = %#v", parsed.Assertions)
	}
}

func TestMergeAssertionPathsWithQuotedKeys(t *testing.T) {
	t.Run("equal root key coalesces assertions", func(t *testing.T) {
		key := "root.key space"
		first := mergeDoc(query.Object(map[string]query.Value{key: query.Integer(3)}), map[string]string{`"root.key space"`: "int"})
		second := mergeDoc(query.Object(map[string]query.Value{key: query.Integer(3)}), map[string]string{`"root.key space"`: "int"})
		parsed := mergeAndParse(t, first, second)
		if got := parsed.Assertions[`"root.key space"`]; got != "int" || len(parsed.Assertions) != 1 {
			t.Fatalf("assertions = %#v", parsed.Assertions)
		}
	})

	t.Run("equal nested array coalesces assertions", func(t *testing.T) {
		rootKey := "root.key space"
		nestedKey := "nested.key"
		value := query.Object(map[string]query.Value{
			rootKey: query.Object(map[string]query.Value{
				nestedKey: query.Array(query.Object(map[string]query.Value{"leaf": query.Integer(3)})),
			}),
		})
		assertionPath := `"root.key space"."nested.key"[0].leaf`
		first := mergeDoc(value, map[string]string{assertionPath: "int"})
		second := mergeDoc(value, map[string]string{assertionPath: "int"})
		parsed := mergeAndParse(t, first, second)
		if got := parsed.Assertions[assertionPath]; got != "int" || len(parsed.Assertions) != 1 {
			t.Fatalf("assertions = %#v", parsed.Assertions)
		}
	})

	t.Run("subtree replacement removes stale quoted-key assertions", func(t *testing.T) {
		rootKey := "root.key space"
		nestedKey := "nested.key"
		oldValue := query.Object(map[string]query.Value{
			rootKey: query.Object(map[string]query.Value{
				nestedKey: query.Array(query.Object(map[string]query.Value{
					"old": query.Integer(1),
				})),
			}),
		})
		newValue := query.Object(map[string]query.Value{
			rootKey: query.Object(map[string]query.Value{
				nestedKey: query.Array(query.Object(map[string]query.Value{
					"winner": query.Integer(2),
				})),
			}),
		})
		stalePath := `"root.key space"."nested.key"[0].old`
		winnerPath := `"root.key space"."nested.key"[0].winner`
		first := mergeDoc(oldValue, map[string]string{stalePath: "int"})
		second := mergeDoc(newValue, map[string]string{winnerPath: "int"})
		parsed := mergeAndParse(t, first, second)
		if got, ok := parsed.Assertions[winnerPath]; !ok || got != "int" {
			t.Fatalf("winning assertion missing: %#v", parsed.Assertions)
		}
		if _, ok := parsed.Assertions[stalePath]; ok || len(parsed.Assertions) != 1 {
			t.Fatalf("stale assertion retained: %#v", parsed.Assertions)
		}
	})
}

func mergeAndParse(t *testing.T, first, second *Document) *Document {
	t.Helper()
	encoded, err := Merge([]MergeInput{{Path: "first.cfx", Document: first}, {Path: "second.cfx", Document: second}}, MergeLast, OutputCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseBytes(encoded, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestMergeWholeValueReplacement(t *testing.T) {
	for _, tc := range []struct {
		name string
		old  query.Value
		next query.Value
	}{
		{"array", query.Array(query.Integer(1)), query.Array(query.Integer(2))},
		{"null", query.Integer(1), query.Null()},
		{"table", query.Object(map[string]query.Value{"old": query.Integer(1)}), query.Integer(2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := mergeDoc(query.Object(map[string]query.Value{"v": tc.old}), nil)
			second := mergeDoc(query.Object(map[string]query.Value{"v": tc.next}), nil)
			_, err := Merge([]MergeInput{{Document: first}, {Document: second}}, MergeError, OutputCfx, Limits{})
			if err == nil {
				t.Fatal("unequal whole-value assignment did not conflict")
			}
			if _, err := Merge([]MergeInput{{Document: first}, {Document: second}}, MergeLast, OutputCfx, Limits{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMergeInvalidWinningAssertion(t *testing.T) {
	a := mergeDoc(query.Object(map[string]query.Value{"n": query.Integer(1)}), map[string]string{"n": "int"})
	b := mergeDoc(query.Object(map[string]query.Value{"n": query.Integer(1)}), map[string]string{"n": "unknown"})
	if output, err := Merge([]MergeInput{{Document: a}, {Document: b}}, MergeLast, OutputCfx, Limits{}); err == nil || output != nil {
		t.Fatalf("Merge output=%q error=%v, want failure with no output", output, err)
	}
}

func TestMergeDeterministicConflictPath(t *testing.T) {
	a := mergeDoc(query.Object(map[string]query.Value{"z": query.Integer(1), "a": query.Integer(1)}), nil)
	b := mergeDoc(query.Object(map[string]query.Value{"z": query.Integer(2), "a": query.Integer(2)}), nil)
	_, err := Merge([]MergeInput{{Path: "first", Document: a}, {Path: "second", Document: b}}, MergeError, OutputCfx, Limits{})
	if err == nil {
		t.Fatal("expected conflict")
	}
	if !strings.Contains(err.Error(), "a") || !strings.Contains(err.Error(), "second") {
		t.Fatalf("diagnostic = %v", err)
	}
}

func TestMergeLimits(t *testing.T) {
	d := mergeDoc(query.Object(map[string]query.Value{"x": query.Integer(1)}), nil)
	for _, tc := range []struct {
		name   string
		inputs []MergeInput
		limits Limits
	}{
		{"input bytes", []MergeInput{{Document: d, Bytes: 2}, {Document: d, Bytes: 2}}, Limits{MaxInputBytes: 3}},
		{"input counter overflow", []MergeInput{{Document: d, Bytes: int64(^uint64(0) >> 1)}, {Document: d, Bytes: 1}}, Limits{MaxInputBytes: int64(^uint64(0) >> 1)}},
		{"visited elements", []MergeInput{{Document: d}, {Document: d}}, Limits{MaxTotalValues: 4}},
		{"output bytes", []MergeInput{{Document: d}, {Document: d}}, Limits{MaxOutputBytes: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output, err := Merge(tc.inputs, MergeLast, OutputCfx, tc.limits)
			if err == nil || output != nil {
				t.Fatalf("Merge output=%q error=%v, want failure with no output", output, err)
			}
		})
	}
}

func TestMergeOutputRepresentability(t *testing.T) {
	doc := mergeDoc(query.Object(map[string]query.Value{"n": query.Integer(1)}), nil)
	output, err := Merge([]MergeInput{{Document: doc}, {Document: doc}}, MergeLast, OutputConf, Limits{})
	if err == nil || output != nil {
		t.Fatalf("Merge output=%q error=%v, want failure with no output", output, err)
	}
}
