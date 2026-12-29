package query

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

func fixture() Value {
	return Object(map[string]Value{
		"name":         String("Ada"),
		"enabled":      Boolean(true),
		"items":        Array(Object(map[string]Value{"n": Integer(3)}), Object(map[string]Value{"n": Integer(1)}), Object(map[string]Value{"n": Integer(2)})),
		"display name": String("value"),
		"nil":          Null(),
	})
}

func run(t *testing.T, src string, input Value) []Value {
	t.Helper()
	got, err := Evaluate(src, input, Limits{})
	if err != nil {
		t.Fatalf("Evaluate(%q): %v", src, err)
	}
	return got
}

func TestGeneratorAndPathEvaluation(t *testing.T) {
	input := fixture()
	cases := []struct {
		name, query string
		want        []Value
	}{
		{"identity", ".", []Value{input}},
		{"nested and quoted key", `.items[1].n, .["display name"]`, []Value{Integer(1), String("value")}},
		{"array iteration", `.items[].n`, []Value{Integer(3), Integer(1), Integer(2)}},
		{"pipe", `.items[] | .n`, []Value{Integer(3), Integer(1), Integer(2)}},
		{"pipe chain", `.items[] | .n | .`, []Value{Integer(3), Integer(1), Integer(2)}},
		{"constructor", `{name, answer: 40 + 2}`, []Value{Object(map[string]Value{"name": String("Ada"), "answer": Integer(42)})}},
		{"array generator", `[(.name, .enabled)]`, []Value{Array(String("Ada"), Boolean(true))}},
		{"missing key", `.missing`, []Value{Null()}},
		{"out of range", `.items[99]`, []Value{Null()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, tc.query, input)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d values, want %d: %#v", len(got), len(tc.want), got)
			}
			for i := range got {
				if !Equal(got[i], tc.want[i]) {
					t.Errorf("value %d = %#v, want %#v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestCheckNestedPaths(t *testing.T) {
	allowed := []string{".", ".section", `.["section"]`, ".a | .b", "{name}", "keys"}
	for _, src := range allowed {
		p, err := Parse(src, Limits{})
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		if err := p.CheckNestedPaths(false); err != nil {
			t.Fatalf("CheckNestedPaths(false) rejected allowed query %q: %v", src, err)
		}
		if err := p.CheckNestedPaths(true); err != nil {
			t.Fatalf("CheckNestedPaths(true) rejected %q: %v", src, err)
		}
	}
	rejected := []string{".section.key", `.section["key"]`, ".a.b.c", ".items[0]", ".items[]", "map(.a.b)", "{nested: .a.b}"}
	for _, src := range rejected {
		p, err := Parse(src, Limits{})
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		if err := p.CheckNestedPaths(true); err != nil {
			t.Fatalf("CheckNestedPaths(true) rejected %q: %v", src, err)
		}
		err = p.CheckNestedPaths(false)
		if err == nil {
			t.Fatalf("CheckNestedPaths(false) accepted nested query %q", src)
		}
		qe, ok := err.(*Error)
		if !ok || qe.Kind != "evaluation" || !strings.Contains(qe.Message, "nested path lookup is not allowed") {
			t.Fatalf("CheckNestedPaths(%q) = %v", src, err)
		}
	}
}

func TestLongPipeAndAddChains(t *testing.T) {
	const operators = 10000
	for _, tc := range []struct {
		name  string
		query string
		count int
	}{
		{"pipe", strings.Repeat("empty | ", operators) + "empty", 0},
		{"addition", strings.Repeat("1 + ", operators) + "1", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program, err := Parse(tc.query, Limits{CallDepth: 8, ASTNodes: 2*operators + 1})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			wantKind := nPipe
			if tc.name == "addition" {
				wantKind = nAdd
			}
			if program.root.kind != wantKind || len(program.root.children) != operators+1 {
				t.Fatalf("chain AST has kind %d and %d operands, want kind %d and %d operands",
					program.root.kind, len(program.root.children), wantKind, operators+1)
			}
			got, err := program.Evaluate(Null())
			if err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
			if len(got) != tc.count {
				t.Fatalf("got %d results, want %d", len(got), tc.count)
			}
			if tc.name == "addition" && !Equal(got[0], Integer(operators+1)) {
				t.Fatalf("addition result = %#v, want %d", got[0], operators+1)
			}
		})
	}

	for _, tc := range []struct {
		query string
		nodes int64
		want  bool
	}{
		{strings.Repeat("empty | ", operators) + "empty", 2*operators + 1, true},
		{strings.Repeat("empty | ", operators) + "empty", 2 * operators, false},
		{strings.Repeat("1 + ", operators) + "1", 2*operators + 1, true},
		{strings.Repeat("1 + ", operators) + "1", 2 * operators, false},
	} {
		_, err := Parse(tc.query, Limits{ASTNodes: tc.nodes})
		if tc.want && err != nil {
			t.Errorf("Parse at ASTNodes %d: %v", tc.nodes, err)
		} else if !tc.want && (err == nil || !strings.Contains(err.Error(), "AST node limit exceeded")) {
			t.Errorf("Parse at ASTNodes %d = %v, want AST node limit exceeded", tc.nodes, err)
		}
	}

	if _, err := Parse(strings.Repeat("1 as $x | ", 1000)+"1", Limits{CallDepth: 32}); err == nil ||
		!strings.Contains(err.Error(), "call depth limit exceeded") {
		t.Fatalf("nested binding error = %v", err)
	}
	conditional := strings.Repeat("if true then ", 9) + "1" + strings.Repeat(" else 0 end", 9)
	if _, err := Evaluate(conditional, Null(), Limits{CallDepth: 8}); err == nil ||
		!strings.Contains(err.Error(), "call depth limit exceeded") {
		t.Fatalf("nested conditional error = %v", err)
	}

	pathChain := strings.Repeat(".a | ", operators) + ".a"
	program, err := Parse(pathChain, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := program.CheckNestedPaths(false); err != nil {
		t.Fatalf("single-step path chain rejected: %v", err)
	}
	program, err = Parse(".a.b", Limits{})
	if err != nil {
		t.Fatal(err)
	}
	err = program.CheckNestedPaths(false)
	qe, ok := err.(*Error)
	if !ok || qe.Span.Start != 0 || qe.Span.End != 4 {
		t.Fatalf("nested path error = %#v, want span [0,4)", err)
	}
}

func TestOperatorsAndBuiltins(t *testing.T) {
	input := fixture()
	cases := []struct {
		query string
		want  Value
	}{
		{`"a" + "b"`, String("ab")},
		{`[1, 2] + [3]`, Array(Integer(1), Integer(2), Integer(3))},
		{`{a: 1} + {a: 2, b: 3}`, Object(map[string]Value{"a": Integer(2), "b": Integer(3)})},
		{`2 < 3`, Boolean(true)},
		{`keys`, Array(String("display name"), String("enabled"), String("items"), String("name"), String("nil"))},
		{`length`, Integer(5)},
		{`type`, String("object")},
		{`has("items")`, Boolean(true)},
	}
	for _, tc := range cases {
		got := run(t, tc.query, input)
		if len(got) != 1 || !Equal(got[0], tc.want) {
			t.Errorf("%s = %#v, want %#v", tc.query, got, tc.want)
		}
	}
	got, err := Evaluate(`select(.enabled)`, input, Limits{})
	if err != nil || len(got) != 1 || !Equal(got[0], input) {
		t.Fatalf("select result = %#v, %v", got, err)
	}
	got, err = Evaluate(`empty`, input, Limits{})
	if err != nil || len(got) != 0 {
		t.Fatalf("empty result = %#v, %v", got, err)
	}
	got, err = Evaluate(`tonumber`, String("-0.0"), Limits{})
	if err != nil || len(got) != 1 || !math.Signbit(got[0].Number.Float) {
		t.Fatalf("tonumber result = %#v, %v", got, err)
	}
	array := Array(Integer(3), Integer(1), Integer(2), Integer(1))
	for _, tc := range []struct {
		query string
		want  []Value
	}{{`sort`, []Value{Integer(1), Integer(1), Integer(2), Integer(3)}}, {`unique`, []Value{Integer(1), Integer(2), Integer(3)}}, {`reverse`, []Value{Array(Integer(1), Integer(2), Integer(1), Integer(3))}}, {`add`, []Value{Integer(7)}}} {
		got, err = Evaluate(tc.query, array, Limits{})
		if err != nil || len(got) != len(tc.want) {
			t.Errorf("%s = %#v, %v, want %#v", tc.query, got, err, tc.want)
			continue
		}
		for i := range got {
			if !Equal(got[i], tc.want[i]) {
				t.Errorf("%s result %d = %#v, want %#v", tc.query, i, got[i], tc.want[i])
			}
		}
	}
	got, err = Evaluate(`sort_by(.n)`, input.Object["items"], Limits{})
	if err != nil || len(got) != 1 || Compare(got[0].Array[0], Object(map[string]Value{"n": Integer(1)})) != 0 {
		t.Fatalf("sort_by result = %#v, %v", got, err)
	}
}

func TestAddChainEvaluationOrder(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  Value
	}{
		{`"a" + "b" + "c"`, String("abc")},
		{`[1] + [2] + [3]`, Array(Integer(1), Integer(2), Integer(3))},
		{`{"x":1} + {"x":2} + {"x":3}`, Object(map[string]Value{"x": Integer(3)})},
	} {
		got := run(t, tc.query, Null())
		if len(got) != 1 || !Equal(got[0], tc.want) {
			t.Errorf("%s = %#v, want %#v", tc.query, got, tc.want)
		}
	}

	query := `9223372036854775807 + 1 + "x"`
	_, err := Evaluate(query, Null(), Limits{})
	qerr, ok := err.(*Error)
	if !ok {
		t.Fatalf("overflow-order error = %T %v, want *Error", err, err)
	}
	if qerr.Message != "integer addition overflow" ||
		qerr.Span.Start != 0 ||
		qerr.Span.End != len(`9223372036854775807 + 1`) {
		t.Fatalf("overflow-order error = %#v, want inner addition overflow span", qerr)
	}

	query = `0 + 9223372036854775807 + 1`
	_, err = Evaluate(query, Null(), Limits{})
	qerr, ok = err.(*Error)
	if !ok || qerr.Message != "integer addition overflow" ||
		qerr.Span.Start != 0 || qerr.Span.End != len(query) {
		t.Fatalf("second-operator overflow = %#v, want full left-associated prefix span", err)
	}
}

func TestResultCapacityPreservesLimits(t *testing.T) {
	items := make([]Value, 4096)
	for i := range items {
		items[i] = Integer(int64(i))
	}
	input := Object(map[string]Value{"items": Array(items...)})

	for _, tc := range []struct {
		name   string
		limits Limits
		want   string
	}{
		{"results", Limits{Results: 1}, "generated result limit exceeded"},
		{"visited elements", Limits{VisitedElements: 1}, "visited element limit exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limits := tc.limits.normalized()
			capacity, reserve := wildcardResultCapacity(
				[]Value{input.Object["items"]},
				limits.Results,
				limits.VisitedElements,
			)
			if reserve || capacity != 0 {
				t.Fatalf("wildcard capacity = %d, reserve = %t, want no reservation", capacity, reserve)
			}
			got, err := Evaluate(".items[]", input, tc.limits)
			qerr, ok := err.(*Error)
			if !ok || qerr.Message != tc.want {
				t.Fatalf("Evaluate error = %T %v, want %q", err, err, tc.want)
			}
			if got != nil {
				t.Fatalf("Evaluate output = %#v, want nil", got)
			}
		})
	}
}

func TestWildcardResultCapacityBoundaries(t *testing.T) {
	values := []Value{Array(Integer(1), Integer(2)), Array(), Array(Integer(3))}
	for _, tc := range []struct {
		name             string
		results, visited int64
		wantReserve      bool
		wantCapacity     int
	}{
		{"exact limits", 3, 3, true, 3},
		{"results one short", 2, 3, false, 0},
		{"visits one short", 3, 2, false, 0},
		{"empty arrays", 0, 0, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs := values
			if tc.name == "empty arrays" {
				inputs = []Value{Array(), Array()}
			}
			capacity, reserve := wildcardResultCapacity(inputs, tc.results, tc.visited)
			if reserve != tc.wantReserve || capacity != tc.wantCapacity {
				t.Fatalf("wildcard capacity = %d, reserve = %t, want %d, %t",
					capacity, reserve, tc.wantCapacity, tc.wantReserve)
			}
		})
	}
}

func TestNumericRulesAndOrdering(t *testing.T) {
	for _, tc := range []struct {
		value int64
		want  bool
	}{
		{0, true},
		{1 << 53, true},
		{(1 << 53) + 1, false},
		{-(1 << 53), true},
		{math.MinInt64, true},
		{math.MaxInt64, false},
		{(1 << 60) + 128, false},
		{(1 << 60) + 1, false},
	} {
		if got := exactFloatInteger(tc.value); got != tc.want {
			t.Errorf("exactFloatInteger(%d) = %t, want %t", tc.value, got, tc.want)
		}
	}
	for _, invalid := range []string{"01", "+1", "1.", ".1", "1e", "9223372036854775808", "1e9999", "1e-9999"} {
		if _, err := ParseNumber(invalid); err == nil {
			t.Errorf("ParseNumber(%q) unexpectedly succeeded", invalid)
		}
	}
	negZero, err := ParseNumber("-0.0")
	if err != nil || !math.Signbit(negZero.Number.Float) {
		t.Fatalf("negative zero not retained: %#v, %v", negZero, err)
	}
	if zero, err := ParseNumber("0e-9999"); err != nil || zero.Number.Float != 0 {
		t.Fatalf("zero exponent = %#v, %v", zero, err)
	}
	if Compare(Integer(9007199254740993), Float(9007199254740992)) <= 0 {
		t.Fatal("integer comparison rounded through binary64")
	}
	if _, err := Evaluate(`9223372036854775807 + 1`, Null(), Limits{}); err == nil {
		t.Fatal("expected integer overflow")
	}
	if _, err := Evaluate(`9007199254740993 + 0.0`, Null(), Limits{}); err == nil {
		t.Fatal("expected inexact mixed numeric promotion")
	}
	if _, err := Evaluate(`tonumber`, String(" 1"), Limits{}); err == nil {
		t.Fatal("tonumber accepted surrounding whitespace")
	}
}

func TestClosedGrammarAndDiagnosticSpans(t *testing.T) {
	for _, src := range []string{".a?", "foo", "foo()", "keys()", "1 +", "[1,]", "{\"x\"}", "1 < 2 < 3", ".a trailing"} {
		if _, err := Parse(src, Limits{}); err == nil {
			t.Errorf("Parse(%q) unexpectedly succeeded", src)
		}
	}
	_, err := Parse(".a\n| @", Limits{})
	qerr, ok := err.(*Error)
	if !ok {
		t.Fatalf("error type = %T", err)
	}
	if qerr.Span.Line != 2 || qerr.Span.Column != 3 || !strings.HasPrefix(err.Error(), "cfx: parse at byte ") {
		t.Fatalf("diagnostic = %#v, %v", qerr, err)
	}
}

func TestQueryNewSyntax(t *testing.T) {
	input := Object(map[string]Value{"items": Array(Null(), Integer(3)), "n": Integer(5)})
	cases := []struct {
		query string
		input Value
		want  []Value
	}{
		{`null // 1`, Null(), []Value{Integer(1)}},
		{`false // 1`, Null(), []Value{Integer(1)}},
		{`0 // 1`, Null(), []Value{Integer(0)}},
		{`"" // 1`, Null(), []Value{String("")}},
		{`empty // 1`, Null(), []Value{Integer(1)}},
		{`.items[] // 9`, input, []Value{Integer(3)}},
		{`.items[] | . // 9`, input, []Value{Integer(9), Integer(3)}},
		{`if true then 1 else 2 end`, Null(), []Value{Integer(1)}},
		{`if false then 1 else 2 end`, Null(), []Value{Integer(2)}},
		{`if 0 then 1 else 2 end`, Null(), []Value{Integer(1)}},
		{`if empty then 1 else 2 end`, Null(), nil},
		{`if true, false then 1 else 2 end`, Null(), []Value{Integer(1), Integer(2)}},
		{`if true then 1 else .x end`, Null(), []Value{Integer(1)}},
		{`1 as $x | $x`, Null(), []Value{Integer(1)}},
		{`1 as $if | $if`, Null(), []Value{Integer(1)}},
		{`1 as $x | 2 as $y | $x + $y`, Null(), []Value{Integer(3)}},
		{`.items[] as $x | $x + 1`, Object(map[string]Value{"items": Array(Integer(1), Integer(2))}), []Value{Integer(2), Integer(3)}},
		{`. key`, Object(map[string]Value{"key": Integer(7)}), []Value{Integer(7)}},
		{`empty as $x | 1`, Null(), nil},
		{`{n: 5} as $x | .n + ($x | .n)`, input, []Value{Integer(10)}},
		{`"abc" | startswith("ab")`, Null(), []Value{Boolean(true)}},
		{`"abc" | endswith("bc")`, Null(), []Value{Boolean(true)}},
		{`"abc" | contains("b")`, Null(), []Value{Boolean(true)}},
		{`"abc" | contains("")`, Null(), []Value{Boolean(true)}},
		{`"abc" | startswith("ab" + "c")`, Null(), []Value{Boolean(true)}},
		{`{if: 1, as: 2, then: 3}`, Null(), []Value{Object(map[string]Value{"if": Integer(1), "as": Integer(2), "then": Integer(3)})}},
		{`{if}`, Object(map[string]Value{"if": Integer(7)}), []Value{Object(map[string]Value{"if": Integer(7)})}},
		{`.end`, Object(map[string]Value{"end": Integer(8)}), []Value{Integer(8)}},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			got := run(t, tc.query, tc.input)
			if len(got) != len(tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
			for i := range got {
				if !Equal(got[i], tc.want[i]) {
					t.Errorf("result %d = %#v, want %#v", i, got[i], tc.want[i])
				}
			}
		})
	}
	program, err := Parse(`1 // 2 // 3`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if program.root.kind != nFallback || len(program.root.children) != 3 {
		t.Fatalf("fallback AST = %#v", program.root)
	}
}

func TestAdditionEvaluatesRightOperandBeforeCardinalityError(t *testing.T) {
	input := Object(map[string]Value{"items": Array(Integer(1), Integer(2))})
	_, err := Evaluate(`.items[] + startswith("x")`, input, Limits{})
	qe, ok := err.(*Error)
	if !ok {
		t.Fatalf("error = %T %v", err, err)
	}
	if qe.Kind != "evaluation" || qe.Message != "startswith requires a string input" {
		t.Fatalf("error = %#v, want startswith input type error", qe)
	}
	if qe.Span.Start != 11 {
		t.Fatalf("error span starts at %d, want right operand at byte 11", qe.Span.Start)
	}
}

func TestQueryNewSyntaxErrors(t *testing.T) {
	cases := []struct {
		query, kind, message  string
		start, end, line, col int
	}{
		{`$x`, "parse", `unbound variable "$x"`, 0, 2, 1, 1},
		{`1 as $x | $y`, "parse", `unbound variable "$y"`, 10, 12, 1, 11},
		{`$x as $x | 1`, "parse", `unbound variable "$x"`, 0, 2, 1, 1},
		{`1 as x | 1`, "parse", "expected $", 5, 6, 1, 6},
		{`1 as $ | 1`, "parse", "expected variable name", 5, 8, 1, 6},
		{`1 as $x 1`, "parse", "expected |", 8, 9, 1, 9},
		{`null + 1`, "evaluation", "addition requires values of the same kind", 0, 8, 1, 1},
		{`if true then 1 end`, "parse", "expected else", 15, 18, 1, 16},
		{`if true 1 else 2 end`, "parse", "expected then", 8, 9, 1, 9},
		{`if true then 1 else 2`, "parse", "expected end", 21, 21, 1, 22},
		{`1 //`, "parse", "expected expression", 4, 4, 1, 5},
		{`// 1`, "parse", "expected expression", 0, 2, 1, 1},
		{`1 as $x | $x.foo`, "parse", "trailing input", 12, 13, 1, 13},
		{`1 | startswith("a")`, "evaluation", "startswith requires a string input", 4, 19, 1, 5},
		{`"a" | startswith(1)`, "evaluation", "startswith argument must produce exactly one string", 6, 19, 1, 7},
		{`"a" | startswith()`, "parse", "startswith requires exactly one argument", 6, 16, 1, 7},
		{`"a" | startswith("a", "b")`, "parse", "startswith requires exactly one argument", 6, 16, 1, 7},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			_, err := Evaluate(tc.query, Null(), Limits{})
			qe, ok := err.(*Error)
			if !ok {
				t.Fatalf("error = %T %v", err, err)
			}
			if qe.Kind != tc.kind || qe.Message != tc.message ||
				qe.Span.Start != tc.start || qe.Span.End != tc.end ||
				qe.Span.Line != tc.line || qe.Span.Column != tc.col {
				t.Fatalf("error = %#v, want %s %q at [%d,%d) line %d column %d", qe, tc.kind, tc.message, tc.start, tc.end, tc.line, tc.col)
			}
		})
	}
	unresolved := &Program{
		source: "$missing",
		root:   &node{kind: nVariable, name: "missing", span: Span{Start: 0, End: 8, Line: 1, Column: 1}},
		limits: Limits{}.normalized(),
	}
	_, err := unresolved.Evaluate(Null())
	qe, ok := err.(*Error)
	if !ok || qe.Kind != "parse" || qe.Message != `unbound variable "$missing"` || qe.Span.Start != 0 || qe.Span.End != 8 {
		t.Fatalf("unresolved AST variable error = %#v", err)
	}
	if _, err := Parse(`1 / 2`, Limits{}); err == nil || !strings.Contains(err.Error(), `unexpected character '/'`) {
		t.Fatalf("single slash error = %v", err)
	}
	if _, err := Evaluate(`1, $x`, Null(), Limits{}); err == nil || !strings.Contains(err.Error(), `unbound variable "$x"`) {
		t.Fatalf("sibling variable error = %v", err)
	}
	_, err = Parse(`. | $missing`, Limits{})
	if err == nil || err.Error() != `cfx: parse at byte 4 (line 1, column 5): unbound variable "$missing"` {
		t.Fatalf("unbound variable diagnostic = %v", err)
	}
}

func TestQueryPrecedence(t *testing.T) {
	for _, tc := range []struct {
		query string
		input Value
		want  Value
	}{
		{`1 | null // 2`, Null(), Integer(2)},
		{`null // 1 | . + 10`, Null(), Integer(11)},
		{`1 + 2 // 3`, Null(), Integer(3)},
		{`if true then 1 else 2 end + 1`, Null(), Integer(2)},
		{`1 as $x | $x + 2 | . + 3`, Null(), Integer(6)},
	} {
		got := run(t, tc.query, tc.input)
		if len(got) != 1 || !Equal(got[0], tc.want) {
			t.Errorf("%s = %#v, want %#v", tc.query, got, tc.want)
		}
	}
	p, err := Parse(`1 as $x | 2 | 3`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if p.root.kind != nBinding || p.root.children[1].kind != nPipe {
		t.Fatalf("binding body did not extend over the pipe chain: %#v", p.root)
	}
}

func TestBindingScope(t *testing.T) {
	for _, tc := range []struct {
		query string
		input Value
		want  []Value
	}{
		{`1 as $x | (2 as $x | $x)`, Null(), []Value{Integer(2)}},
		{`{n: 5} as $x | .n + ($x | .n)`, Object(map[string]Value{"n": Integer(5)}), []Value{Integer(10)}},
		{`1 as $x | [1, 2] | map($x)`, Null(), []Value{Array(Integer(1), Integer(1))}},
		{`empty as $x | $x`, Null(), nil},
	} {
		got := run(t, tc.query, tc.input)
		if len(got) != len(tc.want) {
			t.Errorf("%s = %#v, want %#v", tc.query, got, tc.want)
			continue
		}
		for i := range got {
			if !Equal(got[i], tc.want[i]) {
				t.Errorf("%s result %d = %#v, want %#v", tc.query, i, got[i], tc.want[i])
			}
		}
	}
	for _, query := range []string{`$x as $x | 1`, `1 as $x | 1, $x`, `1 as $x | (2 as $x | $x), $x`} {
		if _, err := Parse(query, Limits{}); err == nil {
			t.Errorf("Parse(%q) unexpectedly resolved an out-of-scope variable", query)
		}
	}
}

func TestNewConstructLimits(t *testing.T) {
	if _, err := Parse(`1 == 2`, Limits{ASTNodes: 2}); err == nil || !strings.Contains(err.Error(), "AST node limit exceeded") {
		t.Fatalf("comparison at ASTNodes 2: got %v, want AST node limit exceeded", err)
	}
	for _, tc := range []struct {
		query string
		limit int64
	}{
		{`1 // 2 // 3`, 4},
		{`if true then 1 else 2 end`, 4},
		{`1 as $x | $x`, 3},
	} {
		if _, err := Parse(tc.query, Limits{ASTNodes: tc.limit}); err != nil {
			t.Errorf("Parse(%q) at ASTNodes %d: %v", tc.query, tc.limit, err)
		}
		if _, err := Parse(tc.query, Limits{ASTNodes: tc.limit - 1}); err == nil {
			t.Errorf("Parse(%q) accepted ASTNodes %d", tc.query, tc.limit-1)
		}
	}
	for _, tc := range []struct {
		query string
		limit int64
	}{
		{`1 as $x | ($x, $x)`, 3},
		{`"abcdef" as $x | $x`, 2},
		{`if true, true then 1 else 2 end`, 4},
		{`1 // 2`, 1},
	} {
		if _, err := Evaluate(tc.query, Null(), Limits{Results: tc.limit}); err != nil {
			t.Errorf("Evaluate(%q) at Results %d: %v", tc.query, tc.limit, err)
		}
		if tc.limit > 1 {
			if _, err := Evaluate(tc.query, Null(), Limits{Results: tc.limit - 1}); err == nil {
				t.Errorf("Evaluate(%q) accepted Results %d", tc.query, tc.limit-1)
			}
		}
	}
	if _, err := Evaluate(`null // 2`, Null(), Limits{Results: 1}); err == nil {
		t.Fatal("fallback evaluated its second operand beyond the result limit")
	}
	if _, err := Evaluate(`"abcdef" as $x | $x`, Null(), Limits{StringBytes: 12}); err != nil {
		t.Fatalf("string bytes at boundary: %v", err)
	}
	if _, err := Evaluate(`"abcdef" as $x | $x`, Null(), Limits{StringBytes: 11}); err == nil {
		t.Fatal("binding variable emissions exceeded string byte budget")
	}
	if _, err := Evaluate(`"abc" as $x | startswith($x)`, String("abc"), Limits{VisitedElements: 1}); err != nil {
		t.Fatalf("string predicate charged visited elements: %v", err)
	}
	if _, err := Parse(strings.Repeat(`1 as $x | `, 1000)+`1`, Limits{CallDepth: 32}); err == nil || !strings.Contains(err.Error(), "call depth limit exceeded") {
		t.Fatalf("deep binding parse error = %v", err)
	}
	if _, err := Parse(strings.Repeat(`1 as $x | `, 8)+`1`, Limits{}); err != nil {
		t.Fatalf("eight nested bindings: %v", err)
	}
	root := &node{kind: nLiteral, value: Integer(1), span: Span{Line: 1, Column: 1}}
	for i := 0; i < 10; i++ {
		root = &node{kind: nBinding, name: "x", span: Span{Line: 1, Column: 1}, children: []*node{{kind: nLiteral, value: Integer(1)}, root}}
	}
	program := &Program{source: "1", root: root, limits: Limits{CallDepth: 2}.normalized()}
	if _, err := program.Evaluate(Null()); err == nil || !strings.Contains(err.Error(), "call depth limit exceeded") {
		t.Fatalf("deep AST evaluation error = %v", err)
	}
}

func TestLimitsAndLimitOverrides(t *testing.T) {
	if err := CheckInputBytes(3, Limits{InputBytes: 2}); err == nil {
		t.Fatal("expected input byte limit")
	}
	if err := CheckInputBytes(2, Limits{InputBytes: 2}); err != nil {
		t.Fatalf("input at byte limit rejected: %v", err)
	}
	if _, err := Parse(`.a`, Limits{QueryBytes: 2}); err != nil {
		t.Fatalf("query at byte limit rejected: %v", err)
	}
	if _, err := Parse(`(.a)`, Limits{ASTNodes: 1}); err == nil {
		t.Fatal("expected AST node limit")
	}
	if _, err := Evaluate(`.items[]`, fixture(), Limits{Results: 2}); err == nil {
		t.Fatal("expected generated result limit")
	}
	if _, err := Evaluate(`.items[]`, fixture(), Limits{VisitedElements: 2}); err == nil {
		t.Fatal("expected visited element limit")
	}
	if _, err := Evaluate(`.items[0]`, fixture(), Limits{PathSteps: 1}); err == nil {
		t.Fatal("expected path step limit")
	}
	if _, err := Parse(`.a`, Limits{QueryBytes: 1}); err == nil {
		t.Fatal("expected query byte limit")
	}
	if _, err := Parse(`((((.))))`, Limits{CallDepth: 2}); err == nil {
		t.Fatal("expected parser nesting limit")
	}
	if _, err := Evaluate(`"abc"`, Null(), Limits{StringBytes: 2}); err == nil {
		t.Fatal("expected string byte limit")
	}
	p, err := Parse(`.`, Limits{OutputBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.CheckOutput([]Value{String("too large")}); err == nil {
		t.Fatal("expected output byte limit")
	}
	if got, err := ParseLimitOverrides([]string{"results=12", "output-bytes=10"}); err != nil || got.Results != 12 || got.OutputBytes != 10 {
		t.Fatalf("override = %#v, %v", got, err)
	}
	for _, bad := range [][]string{{"results=0"}, {"results=1k"}, {"nope=1"}, {"results=1", "results=2"}, {"results=400001"}, {"results=+1"}} {
		if _, err := ParseLimitOverrides(bad); err == nil {
			t.Errorf("overrides %v unexpectedly succeeded", bad)
		}
	}
}

func TestStableValueOrderingAndStringOperations(t *testing.T) {
	objects := Array(Object(map[string]Value{"b": Integer(0)}), Object(map[string]Value{"a": Integer(9)}))
	got, err := Evaluate(`sort`, objects, Limits{})
	if err != nil || Compare(got[0], objects.Array[1]) != 0 {
		t.Fatalf("object sort order: %#v, %v", got, err)
	}
	got = run(t, `length`, String("é🙂"))
	if got[0].Number.Int != 2 {
		t.Fatalf("unicode length = %#v", got)
	}
	got = run(t, `reverse`, String("aé"))
	if got[0].String != "éa" {
		t.Fatalf("unicode reverse = %#v", got)
	}
	invalidUTF8 := String(string([]byte{0xff, 'a', 0xc3}))
	got = run(t, `length`, invalidUTF8)
	if got[0].Number.Int != 3 {
		t.Fatalf("invalid UTF-8 length = %#v, want 3 replacement runes", got)
	}
	got = run(t, `reverse`, invalidUTF8)
	if got[0].String != string([]rune(invalidUTF8.String)[2:])+"a"+string([]rune(invalidUTF8.String)[:1]) {
		t.Fatalf("invalid UTF-8 reverse = %q", got[0].String)
	}
}

func TestOptimizationRegressionCorpus(t *testing.T) {
	input := Object(map[string]Value{
		"deep": Object(map[string]Value{"branch": Object(map[string]Value{"leaf": String("é🙂")})}),
		"rows": Array(
			Object(map[string]Value{"key": String("b"), "value": Integer(math.MaxInt64)}),
			Object(map[string]Value{"key": String("a"), "value": Integer(math.MinInt64)}),
			Object(map[string]Value{"key": String("a"), "value": Float(0.1)}),
		),
	})
	cases := []struct {
		query string
		want  []Value
	}{
		{`.deep.branch.leaf | length`, []Value{Integer(2)}},
		{`.rows | sort_by(.key) | map(.key)`, []Value{Array(String("a"), String("a"), String("b"))}},
		{`9007199254740993 > 9007199254740992.0`, []Value{Boolean(true)}},
		{`9223372036854775807 > -9223372036854775808`, []Value{Boolean(true)}},
		{`-0.0 == 0.0`, []Value{Boolean(true)}},
	}
	for _, tc := range cases {
		got, err := Evaluate(tc.query, input, Limits{})
		if err != nil || len(got) != len(tc.want) {
			t.Errorf("%s = %#v, %v, want %#v", tc.query, got, err, tc.want)
			continue
		}
		for i := range got {
			if !Equal(got[i], tc.want[i]) {
				t.Errorf("%s result %d = %#v, want %#v", tc.query, i, got[i], tc.want[i])
			}
		}
	}
	left := Object(map[string]Value{"b": Integer(2), "a": Integer(1)})
	right := Object(map[string]Value{"a": Integer(1), "b": Integer(2)})
	if Compare(left, right) != 0 || Compare(left, Object(map[string]Value{"a": Integer(1), "b": Integer(3)})) >= 0 {
		t.Fatal("object comparison did not preserve sorted-key ordering")
	}
	if _, err := Evaluate(`.items[]`, Object(map[string]Value{"items": Array(Integer(1), Integer(2))}), Limits{Results: 3}); err != nil {
		t.Fatalf("result limit boundary: %v", err)
	}
	if got, err := Evaluate(`.items[]`, Object(map[string]Value{"items": Array(Integer(1), Integer(2))}), Limits{Results: 2}); err == nil || got != nil ||
		!strings.Contains(err.Error(), "generated result limit exceeded") {
		t.Fatalf("result limit + 1 = %#v, %v", got, err)
	} else if qe, ok := err.(*Error); !ok || qe.Span.Start != 0 || qe.Span.End != len(".items[]") {
		t.Fatalf("result limit error span = %#v, want path span [0,%d)", err, len(".items[]"))
	}
	if _, err := Evaluate(`.items[]`, Object(map[string]Value{"items": Array(Integer(1), Integer(2))}), Limits{VisitedElements: 2}); err != nil {
		t.Fatalf("visited element limit boundary: %v", err)
	}
	if _, err := Evaluate(`.items[]`, Object(map[string]Value{"items": Array(Integer(1), Integer(2))}), Limits{VisitedElements: 1}); err == nil ||
		!strings.Contains(err.Error(), "visited element limit exceeded") {
		t.Fatalf("visited element limit + 1 = %v", err)
	}
}

func TestBuiltinBoundariesAndTypeErrors(t *testing.T) {
	if got := run(t, `keys`, Array(String("x"), String("y")))[0]; !Equal(got, Array(Integer(0), Integer(1))) {
		t.Fatalf("array keys = %#v", got)
	}
	for _, tc := range []struct {
		query string
		input Value
		want  Value
	}{{`tostring`, Integer(12), String("12")}, {`type`, Null(), String("null")}, {`has(1)`, Array(Null(), Null()), Boolean(true)}, {`reverse`, String("ab"), String("ba")}, {`length`, String("é🙂"), Integer(2)}, {`add`, Array(), Null()}} {
		got, err := Evaluate(tc.query, tc.input, Limits{})
		if err != nil || len(got) != 1 || !Equal(got[0], tc.want) {
			t.Errorf("%s on %#v = %#v, %v, want %#v", tc.query, tc.input, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		query string
		input Value
	}{{`keys`, Integer(1)}, {`length`, Boolean(true)}, {`sort`, Object(map[string]Value{})}, {`unique`, Null()}, {`add`, String("not an array")}, {`reverse`, Boolean(false)}, {`has("x")`, Array()}, {`has(0)`, Object(map[string]Value{})}, {`tonumber`, Boolean(true)}, {`map(.)`, String("not an array")}} {
		if _, err := Evaluate(tc.query, tc.input, Limits{}); err == nil {
			t.Errorf("%s on %#v unexpectedly succeeded", tc.query, tc.input)
		}
	}
	if _, err := Evaluate(`"a" + 1`, Null(), Limits{}); err == nil {
		t.Fatal("incompatible addition unexpectedly succeeded")
	}
}

func TestMapEvaluatesExpressionPerArrayElement(t *testing.T) {
	input := Array(
		Object(map[string]Value{"values": Array(Integer(1), Integer(2))}),
		Object(map[string]Value{"values": Array(Integer(3))}),
	)
	got, err := Evaluate(`map(.values[])`, input, Limits{})
	want := Array(Integer(1), Integer(2), Integer(3))
	if err != nil || len(got) != 1 || !Equal(got[0], want) {
		t.Fatalf("map(.values[]) = %#v, %v, want %#v", got, err, want)
	}

	got, err = Evaluate(`map(. + 1)`, Array(Integer(1), Integer(2)), Limits{})
	want = Array(Integer(2), Integer(3))
	if err != nil || len(got) != 1 || !Equal(got[0], want) {
		t.Fatalf("map(. + 1) = %#v, %v, want %#v", got, err, want)
	}
	if _, err = Evaluate(`map(.)`, Array(Integer(1), Integer(2)), Limits{VisitedElements: 1}); err == nil {
		t.Fatal("map did not charge visited elements")
	}
}

func TestTostringEnforcesStringBudget(t *testing.T) {
	input := Array(String("x"))
	if got, err := Evaluate(`tostring`, input, Limits{StringBytes: 5}); err != nil || len(got) != 1 || got[0].String != `["x"]` {
		t.Fatalf("tostring at string limit = %#v, %v", got, err)
	}
	if _, err := Evaluate(`tostring`, input, Limits{StringBytes: 4}); err == nil {
		t.Fatal("tostring exceeded the string budget")
	}
	large := Object(map[string]Value{"value": String(strings.Repeat("x", 1<<20))})
	if _, err := Evaluate(`tostring`, large, Limits{StringBytes: 32}); err == nil {
		t.Fatal("tostring accepted a value beyond the string budget")
	}
}

func FuzzParseAndEvaluate(f *testing.F) {
	for _, seed := range []string{".", `.items[] | .n`, `[1, 2, 3]`, `{name: "Ada"}`, `select(.enabled)`, `1 + 2`, `"bad\q"`, `1e-9999`, `if x then y end`, `null // 1`, `if . then 1 else 2 end`, `1 as $x | $x`, `"abc" | startswith("a")`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 4096 {
			return
		}
		p, err := Parse(src, Limits{QueryBytes: 4096, ASTNodes: 4096, CallDepth: 32, PathSteps: 32, Results: 4096, VisitedElements: 4096, StringBytes: 4096})
		if err == nil {
			_, _ = p.Evaluate(fixture())
		}
	})
}

func FuzzParseNumber(f *testing.F) {
	for _, seed := range []string{"0", "-0", "1", "-42", "1.25", "1e10", "01", "1e-9999", "9223372036854775808"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 1024 {
			return
		}
		_, _ = ParseNumber(s)
	})
}

func FuzzEvaluateBoundedValues(f *testing.F) {
	f.Add([]byte(".items[] | .value"), []byte("object array string number"))
	f.Add([]byte("keys"), []byte{0xff, 0x00, 0x7f})
	f.Add([]byte("sort_by(.score)"), []byte("score=1 score=2"))
	f.Fuzz(func(t *testing.T, src, data []byte) {
		if len(src) > 4096 || len(data) > 4096 {
			return
		}
		input := fuzzValue(data, 0)
		limits := Limits{
			QueryBytes:      4096,
			ASTNodes:        4096,
			CallDepth:       32,
			PathSteps:       32,
			Results:         256,
			VisitedElements: 4096,
			StringBytes:     4096,
			OutputBytes:     8192,
		}
		program, err := Parse(string(src), limits)
		if err != nil {
			return
		}
		_, _ = program.Evaluate(input)
	})
}

func fuzzValue(data []byte, depth int) Value {
	if len(data) == 0 {
		return Null()
	}
	kind := data[0] % 6
	rest := data[1:]
	if depth >= 3 {
		kind %= 4
	}
	switch kind {
	case 0:
		return Null()
	case 1:
		return Boolean(data[0]&1 != 0)
	case 2:
		return String(string(rest[:min(len(rest), 128)]))
	case 3:
		return Integer(int64(int8(data[0])))
	case 4:
		items := make([]Value, 0, min(len(rest), 8))
		for i := 0; i < len(rest) && i < 8; i++ {
			items = append(items, fuzzValue(rest[i:i+1], depth+1))
		}
		return Array(items...)
	default:
		object := make(map[string]Value)
		for i := 0; i+1 < len(rest) && i < 16; i += 2 {
			object[string([]byte{rest[i]})] = fuzzValue(rest[i+1:i+2], depth+1)
		}
		return Object(object)
	}
}

func TestUnicodePositions(t *testing.T) {
	for _, tc := range []struct {
		src                  string
		line, column, offset int
	}{
		{`"é" @`, 1, 5, 5},
		{"\"🙂\"\n  @", 2, 3, 9},
		{`"é" | $x`, 1, 7, 7},
	} {
		_, err := Parse(tc.src, Limits{})
		e, ok := err.(*Error)
		if !ok || e.Span.Line != tc.line || e.Span.Column != tc.column || e.Span.Start != tc.offset {
			t.Errorf("Parse(%q) = %v, want line %d column %d byte %d", tc.src, err, tc.line, tc.column, tc.offset)
		}
	}
	_, err := Parse(`"é" |`, Limits{})
	e, ok := err.(*Error)
	if !ok || e.Span.Column != 6 {
		t.Fatalf("parser span = %v", err)
	}
}

func TestAddChargesVisitsAndPreservesKinds(t *testing.T) {
	if _, err := Evaluate("add", Array(Integer(1), Integer(2), Integer(3)), Limits{VisitedElements: 1}); err == nil {
		t.Fatal("add did not charge visited elements")
	}
	for _, tc := range []struct{ in, want Value }{
		{Array(String("a"), String("b"), String("c")), String("abc")},
		{Array(Array(Integer(1)), Array(Integer(2))), Array(Integer(1), Integer(2))},
		{Array(Object(map[string]Value{"a": Integer(1)}), Object(map[string]Value{"a": Integer(2)})), Object(map[string]Value{"a": Integer(2)})},
	} {
		got, err := Evaluate("add", tc.in, Limits{})
		if err != nil || len(got) != 1 || !Equal(got[0], tc.want) {
			t.Errorf("add = %#v, %v", got, err)
		}
	}
	if _, err := Evaluate("add", Array(String("a"), Integer(2)), Limits{}); err == nil {
		t.Fatal("mixed addition accepted")
	}
}

func TestIdentityDetection(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want bool
	}{{".", true}, {"((.))", true}, {". | .", false}, {".a", false}, {"{}", false}, {`. as $x | $x`, false}, {`if true then . else . end`, false}, {`null // .`, false}} {
		p, err := Parse(tc.src, Limits{})
		if err != nil || p.IsIdentity() != tc.want {
			t.Errorf("%s: %v", tc.src, err)
		}
	}
	p, err := Parse(`if true then .a.b else . end`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.CheckNestedPaths(false); err == nil || !strings.Contains(err.Error(), "nested path lookup is not allowed") {
		t.Fatalf("nested path in conditional branch was not rejected: %v", err)
	}
}

func BenchmarkParseManyExpressions(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			src := strings.Repeat("empty,", n-1) + "empty"
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := Parse(src, Limits{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
