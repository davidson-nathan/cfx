package cfx

import (
	"math"
	"strings"
	"testing"
)

func TestTableGetters(t *testing.T) {
	table := Table{
		"name":    String{S: "hello"},
		"port":    Int{I: 8080},
		"ratio":   Float{F: 3.14},
		"enabled": Bool{B: true},
		"items":   Array{V: []Value{Int{I: 1}, Int{I: 2}}},
		"section": TableValue{T: Table{"key": String{S: "value"}}},
	}
	if got, ok := table.GetString("name"); !ok || got != "hello" {
		t.Errorf("GetString = (%q, %v)", got, ok)
	}
	if got, ok := table.GetInt("port"); !ok || got != 8080 {
		t.Errorf("GetInt = (%d, %v)", got, ok)
	}
	if got, ok := table.GetFloat("ratio"); !ok || got != 3.14 {
		t.Errorf("GetFloat = (%f, %v)", got, ok)
	}
	if got, ok := table.GetBool("enabled"); !ok || !got {
		t.Errorf("GetBool = (%v, %v)", got, ok)
	}
	if got, ok := table.GetArray("items"); !ok || len(got) != 2 {
		t.Errorf("GetArray = (%v, %v)", got, ok)
	}
	if got, ok := table.GetTable("section"); !ok || got["key"] != (String{S: "value"}) {
		t.Errorf("GetTable = (%v, %v)", got, ok)
	}
	if _, ok := table.GetFloat("name"); ok {
		t.Error("GetFloat accepted a string")
	}
	if _, ok := table.GetTable("missing"); ok {
		t.Error("GetTable accepted a missing key")
	}
}

func TestTablePathAndSplitPath(t *testing.T) {
	root := Table{
		"server": TableValue{T: Table{
			"tls": TableValue{T: Table{
				"cert": String{S: "/etc/cert.pem"},
			}},
		}},
		"plain": String{S: "value"},
	}
	if got, ok := root.Path("server.tls.cert"); !ok || got != (String{S: "/etc/cert.pem"}) {
		t.Fatalf("Path(server.tls.cert) = (%v, %v)", got, ok)
	}
	if got, ok := root.Path("server"); !ok {
		t.Fatal("Path(server) did not find a table")
	} else if _, ok := got.(TableValue); !ok {
		t.Fatalf("Path(server) = %T, want TableValue", got)
	}
	for _, path := range []string{"missing.key", "plain.child", ""} {
		if _, ok := root.Path(path); ok {
			t.Errorf("Path(%q) unexpectedly succeeded", path)
		}
	}

	cases := map[string][]string{
		"a.b.c": {"a", "b", "c"},
		"a":     {"a"},
		"":      nil,
	}
	for input, want := range cases {
		got := SplitPath(input)
		if len(got) != len(want) {
			t.Errorf("SplitPath(%q) = %v, want %v", input, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("SplitPath(%q)[%d] = %q, want %q", input, i, got[i], want[i])
			}
		}
	}
	indexed := Table{
		"products": Array{V: []Value{
			TableValue{T: Table{"name": String{S: "Hammer"}}},
		}},
	}
	if got, ok := indexed.Path("products[0].name"); !ok || got != (String{S: "Hammer"}) {
		t.Fatalf("Path(products[0].name) = (%v, %v)", got, ok)
	}
	if got := SplitPath("products[0].name"); len(got) != 3 || got[0] != "products" || got[1] != "\x000" || got[2] != "name" {
		t.Fatalf("indexed SplitPath = %q", got)
	}
	for _, path := range []string{"products..name", "products[]", "products[-1].name", "products[+1].name", "products[01].name"} {
		if _, ok := indexed.Path(path); ok {
			t.Fatalf("Path(%q) accepted a malformed path", path)
		}
	}
}

func TestValueTypesAndNames(t *testing.T) {
	cases := []struct {
		value Value
		kind  ValueKind
		name  string
	}{
		{String{S: "x"}, KindString, "string"},
		{Int{I: 1}, KindInt, "integer"},
		{Float{F: 1}, KindFloat, "float"},
		{Bool{B: true}, KindBool, "boolean"},
		{Null{}, KindNull, "null"},
		{Array{}, KindArray, "array"},
		{TableValue{T: Table{}}, KindTable, "table"},
	}
	for _, tc := range cases {
		if got := tc.value.Kind(); got != tc.kind || got.String() != tc.name {
			t.Errorf("%T Kind() = %q (%d), want %q (%d)", tc.value, got.String(), got, tc.name, tc.kind)
		}
	}
	if got := ValueKind(99).String(); got != "unknown" {
		t.Errorf("unknown ValueKind.String() = %q", got)
	}
}

func TestDocumentAssertionsAndEquality(t *testing.T) {
	first := &Config{
		Root: Table{
			"value":  Float{F: math.Copysign(0, -1)},
			"nested": TableValue{T: Table{"ok": Bool{B: true}}},
		},
		Assertions: map[string]string{"value": "float"},
	}
	second := &Config{
		Root: Table{
			"value":  Float{F: math.Copysign(0, -1)},
			"nested": TableValue{T: Table{"ok": Bool{B: true}}},
		},
		Assertions: map[string]string{"value": "float"},
	}
	if !ConfigEqual(first, second) || !first.Equal(second) {
		t.Fatal("equal documents were not equal")
	}
	if got, ok := first.Assertion("value"); !ok || got != "float" {
		t.Fatalf("Assertion(value) = (%q, %v)", got, ok)
	}
	second.Root["value"] = Float{F: 0}
	if ConfigEqual(first, second) {
		t.Fatal("signed zeroes were treated as equal")
	}
	if _, ok := first.Assertion(""); ok {
		t.Fatal("empty assertion path unexpectedly succeeded")
	}
}

func TestValueEqualIsRecursiveAndTypeSensitive(t *testing.T) {
	array := Array{V: []Value{Int{I: 1}, TableValue{T: Table{"ok": Bool{B: true}}}}}
	if !ValueEqual(array, cloneValue(array)) {
		t.Fatal("cloned value was not equal")
	}
	if ValueEqual(Int{I: 1}, Float{F: 1}) {
		t.Fatal("integer and float were treated as equal")
	}
	if ValueEqual(array, Array{V: []Value{Int{I: 2}}}) {
		t.Fatal("different arrays were treated as equal")
	}
}

// nestedContainers is the expected value of "[{a = [1, {b = null}]}]".
var nestedContainers = Array{V: []Value{TableValue{T: Table{
	"a": Array{V: []Value{Int{I: 1}, TableValue{T: Table{"b": Null{}}}}},
}}}}

var valueLiteralCases = []struct {
	name string
	text string
	want Value
}{
	{"string", `"hello"`, String{S: "hello"}},
	{"escaped string", "\"a\\\"b\\\\c\\n\\t\"", String{S: "a\"b\\c\n\t"}},
	{"multiline string", "\"\"\"line one\nline two\"\"\"", String{S: "line one\nline two"}},
	{"integer", "42", Int{I: 42}},
	{"negative integer", "-7", Int{I: -7}},
	{"float", "3.5", Float{F: 3.5}},
	{"negative float", "-0.5", Float{F: -0.5}},
	{"exponent float", "1e3", Float{F: 1000}},
	{"true", "true", Bool{B: true}},
	{"false", "false", Bool{B: false}},
	{"null", "null", Null{}},
	{"empty array", "[]", Array{V: []Value{}}},
	{"array", `[1, "two", true]`, Array{V: []Value{Int{I: 1}, String{S: "two"}, Bool{B: true}}}},
	{"array with trailing comma", "[1, 2,]", Array{V: []Value{Int{I: 1}, Int{I: 2}}}},
	{"multiline array", "[1,\n 2]", Array{V: []Value{Int{I: 1}, Int{I: 2}}}},
	{"empty inline table", "{}", TableValue{T: Table{}}},
	{"inline table", `{a = 1, b = "x"}`, TableValue{T: Table{"a": Int{I: 1}, "b": String{S: "x"}}}},
	{"nested containers", `[{a = [1, {b = null}]}]`, nestedContainers},
	{"leading whitespace", " 42", Int{I: 42}},
	{"leading block comment", "/* note */ 42", Int{I: 42}},
	{"trailing whitespace", "42 \t\n", Int{I: 42}},
	{"trailing hash comment", "42 # note", Int{I: 42}},
	{"trailing slash comment", "42 // note", Int{I: 42}},
	{"trailing block comment", "42 /* note */", Int{I: 42}},
	{"trailing comment lines", "42\n# note\n\n", Int{I: 42}},
	{"comment inside array", "[1, # note\n 2]", Array{V: []Value{Int{I: 1}, Int{I: 2}}}},
}

func TestParseValueLiterals(t *testing.T) {
	for _, tc := range valueLiteralCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseValue(tc.text, Options{Mode: ModeCfx})
			if err != nil {
				t.Fatalf("ParseValue(%q): %v", tc.text, err)
			}
			if !ValueEqual(got, tc.want) {
				t.Fatalf("ParseValue(%q) = %#v, want %#v", tc.text, got, tc.want)
			}
			fromBytes, err := ParseValueBytes([]byte(tc.text), Options{Mode: ModeCfx})
			if err != nil || !ValueEqual(fromBytes, tc.want) {
				t.Fatalf("ParseValueBytes(%q) = (%#v, %v), want %#v", tc.text, fromBytes, err, tc.want)
			}
		})
	}
}

func TestParseValueMatchesDocumentValue(t *testing.T) {
	for _, tc := range valueLiteralCases {
		doc := mustParseSyntax(t, "k = "+tc.text+"\n", ModeCfx)
		want, ok := doc.Values().Root["k"]
		if !ok {
			t.Fatalf("document value for %q is missing", tc.text)
		}
		got, err := ParseValue(tc.text, Options{Mode: ModeCfx})
		if err != nil {
			t.Fatalf("ParseValue(%q): %v", tc.text, err)
		}
		if !ValueEqual(got, want) {
			t.Fatalf("ParseValue(%q) = %#v, document value %#v", tc.text, got, want)
		}
	}
}

func TestParseValueRejectsTrailingContent(t *testing.T) {
	cases := []struct{ prefix, rest string }{
		{"1 ", "2"},
		{"1\n", "2"},
		{"1\n", "x = 2"},
		{"1\n", "[section]"},
		{"1\n\n", "2"},
		{"1", ","},
		{"1 ", "]"},
		{"1 ", "= 2"},
		{"true ", "false"},
		{"null ", "null"},
		{`"a" `, `"b"`},
		{"[1] ", "[2]"},
		{"{a = 1} ", "x"},
		{"1 /* note */ ", "2"},
	}
	for _, tc := range cases {
		text := tc.prefix + tc.rest
		got, err := ParseValue(text, Options{Mode: ModeCfx})
		if err == nil {
			t.Errorf("ParseValue(%q) = %#v, want an error", text, got)
			continue
		}
		if got != nil {
			t.Errorf("ParseValue(%q) returned %#v with an error", text, got)
		}
		structured := requireErrorCategory(t, err, ErrorCategoryUnexpectedToken)
		if !structured.OffsetValid || structured.Offset != len(tc.prefix) || structured.Pos() != len(tc.prefix) {
			t.Errorf("ParseValue(%q): offset = (%d, %v, %d), want %d",
				text, structured.Offset, structured.OffsetValid, structured.Pos(), len(tc.prefix))
		}
		if structured.Message != "unexpected content after the value" {
			t.Errorf("ParseValue(%q): message = %q", text, structured.Message)
		}
	}

	_, err := ParseValue("1\n\n2", Options{Mode: ModeCfx})
	structured := requireErrorCategory(t, err, ErrorCategoryUnexpectedToken)
	if structured.Line != 3 || structured.Column != 1 || structured.Position == nil {
		t.Errorf("position = (%d, %d, %v), want line 3 column 1",
			structured.Line, structured.Column, structured.Position)
	}
}

func TestParseValueRejectsInvalidLiterals(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		category ErrorCategory
		offset   int
		message  string
	}{
		{"empty input", "", ErrorCategoryUnexpectedToken, 0, "expected a value"},
		{"whitespace only", " \t\n", ErrorCategoryUnexpectedToken, 2, "expected a value"},
		{"comment only", "# note", ErrorCategoryUnexpectedToken, 0, "expected a value"},
		{"newline before value", "\n1", ErrorCategoryUnexpectedToken, 0, "expected a value"},
		{"bare word", "word", ErrorCategoryUnexpectedToken, 0, "expected a value"},
		{"stray symbol", "$", ErrorCategoryUnexpectedToken, 0, "invalid token in value"},
		{"plus-signed number", "+1", ErrorCategoryInvalidNumber, 0, "invalid number literal"},
		{"unterminated string", `"abc`, ErrorCategoryInvalidString, 0, "invalid string literal"},
		{"invalid escape", `"a\qb"`, ErrorCategoryInvalidEscape, 2, "invalid escape sequence in string literal"},
		{"raw tab in string", "\"a\tb\"", ErrorCategoryInvalidString, 2, "invalid string literal"},
		{"leading zero", "01", ErrorCategoryInvalidNumber, 0, "invalid number literal"},
		{"trailing decimal point", "1.", ErrorCategoryInvalidNumber, 0, "invalid number literal"},
		{"non-finite float", "1e999", ErrorCategoryNonFiniteFloat, 0, "non-finite float literal is not a CFX value"},
		{"non-finite spelling", "nan", ErrorCategoryNonFiniteFloat, 0, "non-finite float literal is not a CFX value"},
		{"integer overflow", "9223372036854775808", ErrorCategoryIntegerOverflow, 0, "integer literal overflows int64"},
		{"float underflow", "1e-999", ErrorCategoryFloatUnderflow, 0, "float literal underflows binary64"},
		{"unterminated array", "[1, 2", ErrorCategoryUnexpectedToken, 5, "unexpected token in value"},
		{"unterminated inline table", "{a = 1", ErrorCategoryUnexpectedToken, 6, "unexpected token in value"},
		{"missing inline equals", "{a 1}", ErrorCategoryUnexpectedToken, 3, "unexpected token in value"},
		{"dotted inline key", "{a.b = 1}", ErrorCategoryUnexpectedToken, 2, "unexpected token in value"},
		{"duplicate inline key", "{a = 1, a = 2}", ErrorCategoryDuplicateKey, 8, "duplicate key in inline table"},
		{"numeric inline key", "{1a = 1}", ErrorCategoryInvalidKey, 1, "invalid key in inline table"},
		{"empty quoted inline key", `{"" = 1}`, ErrorCategoryInvalidKey, 1, "invalid key in inline table"},
		{"invalid UTF-8", "\"a\xffb\"", ErrorCategoryInvalidUTF8, 2, "invalid UTF-8 encoding"},
		{"bare carriage return", "[1,\r 2]", ErrorCategoryUnexpectedToken, 3, "bare carriage return is not a line ending"},
		{"control character in comment", "1 # a\x01b", ErrorCategoryUnexpectedToken, 5, "control character in comment"},
		{"unterminated block comment", "1 /* note", ErrorCategoryUnexpectedToken, 2, "unexpected content after the value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseValue(tc.text, Options{Mode: ModeCfx})
			if err == nil {
				t.Fatalf("ParseValue(%q) = %#v, want an error", tc.text, got)
			}
			structured := requireErrorCategory(t, err, tc.category)
			if !structured.OffsetValid || structured.Offset != tc.offset || structured.Pos() != tc.offset {
				t.Errorf("offset = (%d, %v, %d), want (%d, true, %d)",
					structured.Offset, structured.OffsetValid, structured.Pos(), tc.offset, tc.offset)
			}
			if structured.Message != tc.message {
				t.Errorf("message = %q, want %q", structured.Message, tc.message)
			}
		})
	}
}

func TestParseValueRequiresCfxMode(t *testing.T) {
	for _, mode := range []Mode{ModeConf, ModeIni} {
		got, err := ParseValue("1", Options{Mode: mode})
		if err == nil {
			t.Fatalf("ParseValue in mode %d = %#v, want an error", mode, got)
		}
		structured := requireErrorCategory(t, err, ErrorCategoryUnsupportedRepresentation)
		if !strings.Contains(structured.Message, "plain strings") {
			t.Errorf("message = %q, want it to state that values are plain strings", structured.Message)
		}
	}
	for _, opts := range []Options{{}, {Mode: ModeAuto}} {
		_, err := ParseValueBytes([]byte("1"), opts)
		_ = requireErrorCategory(t, err, ErrorCategoryInvalidMode)
	}
	_, err := ParseValueBytes([]byte("1"), Options{Mode: Mode(99)})
	_ = requireErrorCategory(t, err, ErrorCategoryInvalidMode)
}

func TestParseValueErrorsDoNotQuoteInput(t *testing.T) {
	const secret = "s3cr3t"
	cases := []struct {
		text     string
		category ErrorCategory
	}{
		{"9223372036854775808", ErrorCategoryIntegerOverflow},
		{"1e999", ErrorCategoryNonFiniteFloat},
		{"1e-999", ErrorCategoryFloatUnderflow},
		{"01", ErrorCategoryInvalidNumber},
		{`"` + secret + `\q"`, ErrorCategoryInvalidEscape},
		{`"\u12` + secret + `"`, ErrorCategoryInvalidEscape},
		{"{" + secret + " = 1, " + secret + " = 2}", ErrorCategoryDuplicateKey},
		{`"` + secret + `" ` + secret, ErrorCategoryUnexpectedToken},
	}
	for _, tc := range cases {
		_, err := ParseValue(tc.text, Options{Mode: ModeCfx})
		structured := requireErrorCategory(t, err, tc.category)
		if strings.Contains(err.Error(), secret) || strings.Contains(structured.Message, secret) {
			t.Errorf("ParseValue(%q) diagnostic quotes the input: %q", tc.text, err.Error())
		}
		if strings.Contains(err.Error(), tc.text) {
			t.Errorf("ParseValue(%q) diagnostic contains the input: %q", tc.text, err.Error())
		}
		if structured.Cause != nil {
			t.Errorf("ParseValue(%q) diagnostic chains the parser message: %v", tc.text, structured.Cause)
		}
	}
}

func TestParseValueAppliesLimits(t *testing.T) {
	assignment := int64(len("k = 42\n"))
	if _, err := ParseValue("42", Options{Mode: ModeCfx, MaxInputBytes: assignment}); err != nil {
		t.Fatalf("MaxInputBytes covering the assignment: %v", err)
	}
	_, err := ParseValue("42", Options{Mode: ModeCfx, MaxInputBytes: assignment - 1})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if structured.Message != "input exceeds limit of 6 bytes" || structured.Offset != 1 {
		t.Errorf("input limit = (%q, %d), want (\"input exceeds limit of 6 bytes\", 1)", structured.Message, structured.Offset)
	}

	if _, err := ParseValue("[1]", Options{Mode: ModeCfx, MaxNestingDepth: 1}); err != nil {
		t.Fatalf("MaxNestingDepth 1 for [1]: %v", err)
	}
	_, err = ParseValue("[[1]]", Options{Mode: ModeCfx, MaxNestingDepth: 1})
	structured = requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !strings.Contains(structured.Message, "nesting depth") || structured.Offset != 1 {
		t.Errorf("nesting limit = (%q, %d)", structured.Message, structured.Offset)
	}

	_, err = ParseValue(`"abcd"`, Options{Mode: ModeCfx, MaxStringBytes: 3})
	structured = requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !strings.Contains(structured.Message, "string bytes") {
		t.Errorf("string limit message = %q", structured.Message)
	}

	_, err = ParseValue("42", Options{Mode: ModeCfx, MaxInputBytes: -1})
	_ = requireErrorCategory(t, err, ErrorCategoryResourceLimit)
}
