package cfx

import (
	"errors"
	"fmt"
	"testing"
)

func TestParseKeyPathComponents(t *testing.T) {
	cases := []struct {
		path string
		want []string
	}{
		{"a", []string{"a"}},
		{"a.b.c", []string{"a", "b", "c"}},
		{"a b.c", []string{"a b", "c"}},
		{"é.ü", []string{"é", "ü"}},
		{"🔑.日本語", []string{"🔑", "日本語"}},
		{"products[0]", []string{"products", "\x000"}},
		{"products[0].name", []string{"products", "\x000", "name"}},
		{"grid[0][1]", []string{"grid", "\x000", "\x001"}},
		{"grid[0][1].cell", []string{"grid", "\x000", "\x001", "cell"}},
		{"products[12]", []string{"products", "\x0012"}},
		{`a\.b.c`, []string{"a.b", "c"}},
		{`a\\b`, []string{`a\b`}},
		{`a\[b`, []string{"a[b"}},
		{`\.\[\\`, []string{`.[\`}},
		{`\[0]`, []string{"[0]"}},
		{`a."b.c".d`, []string{"a", "b.c", "d"}},
		{`"a.b"`, []string{"a.b"}},
		{`"a[0]"`, []string{"a[0]"}},
		{`"say \"hi\""`, []string{`say "hi"`}},
		{`"C:\\dir"`, []string{`C:\dir`}},
		{`a]b`, []string{"a]b"}},
		{`a"b`, []string{`a"b`}},
	}
	for _, tc := range cases {
		got, err := ParseKeyPath(tc.path)
		if err != nil {
			t.Errorf("ParseKeyPath(%q): %v", tc.path, err)
			continue
		}
		if !samePath(got, tc.want) {
			t.Errorf("ParseKeyPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestParseKeyPathIndexesUseDecodedPathForm(t *testing.T) {
	const path = "products[12].details[0]"
	got, err := ParseKeyPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := SplitPath(path); !samePath(got, want) {
		t.Fatalf("ParseKeyPath(%q) = %q, want %q", path, got, want)
	}
	if got[1] != "\x0012" || got[3] != "\x000" {
		t.Fatalf("index elements = %q, want %q", []string{got[1], got[3]}, []string{"\x0012", "\x000"})
	}
	if index, ok := pathIndexComponent(got[1]); !ok || index != 12 {
		t.Fatalf("pathIndexComponent(%q) = (%d, %v)", got[1], index, ok)
	}
}

func TestParseKeyPathErrors(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		pos    int
		reason string
	}{
		{"empty path", "", 0, "key path must not be empty"},
		{"leading dot", ".a", 0, "empty key component"},
		{"trailing dot", "a.", 2, "empty key component"},
		{"doubled dot", "a..b", 2, "empty key component"},
		{"dot before index", "a.[0]", 2, "empty key component"},
		{"dot after quoted key", `a."b".`, 6, "empty key component"},
		{"offset is a byte offset, not a column", "éé..x", 5, "empty key component"},
		{"leading index", "[0].a", 0, "key path must start with a key component, not an array index"},
		{"empty index", "a[]", 2, "empty array index"},
		{"nondigit index", "a[x]", 2, "expected a digit in array index"},
		{"negative index", "a[-1]", 2, "expected a digit in array index"},
		{"spaced index", "a[ 0]", 2, "expected a digit in array index"},
		{"leading zero", "a[01]", 2, "array index must not have leading zeros"},
		{"leading zeros only", "a[00]", 2, "array index must not have leading zeros"},
		{"index beyond uint64", "a[99999999999999999999]", 2, "array index is too large"},
		{"index beyond int", "a[9223372036854775808]", 2, "array index is too large"},
		{"unterminated index", "a[1", 1, "unterminated array index"},
		{"unterminated empty index", "a[", 1, "unterminated array index"},
		{"junk in index", "a[1x]", 3, "expected ']' to close array index"},
		{"junk after index", "a[0]b", 4, "expected '.' or an array index after ']'"},
		{"junk after quoted key", `a."b"c`, 5, "expected '.' or the end of the key path after a quoted key"},
		{"index after quoted key", `a."b"[0]`, 5, "a quoted key cannot be followed by an array index"},
		{"unterminated quoted key", `a."b`, 2, "unterminated quoted key"},
		{"lone quote", `"`, 0, "unterminated quoted key"},
		{"unknown escape", `a\xb`, 1, "invalid escape sequence"},
		{"escaped quote outside quotes", `a\"b`, 1, "invalid escape sequence"},
		{"escaped closing bracket", `a\]`, 1, "invalid escape sequence"},
		{"trailing backslash", `a\`, 1, "trailing backslash"},
		{"trailing backslash in quotes", `a."b\`, 4, "trailing backslash"},
		{"unknown escape in quotes", `a."b\nc"`, 4, "invalid escape sequence"},
		{"NUL byte", "a\x00b", 1, "NUL byte in key path"},
		{"NUL byte in quotes", "a.\"b\x00\"", 4, "NUL byte in key path"},
		{"control character in unquoted key", "a.\x01b", 2, "control character in unquoted key"},
		{"DEL in unquoted key", "a.\x7fb", 2, "control character in unquoted key"},
		{"C1 control in unquoted key", "a.\u0080b", 2, "control character in unquoted key"},
		{"invalid UTF-8 in unquoted key", "a.\xffb", 2, "invalid UTF-8 encoding"},
		{"unquoted key offsets are byte offsets", "é.\xff", 3, "invalid UTF-8 encoding"},
		{"empty quoted key", `""`, 0, "quoted key must not be empty"},
		{"empty quoted key in path", `a."".b`, 2, "quoted key must not be empty"},
		{"control character in quoted key", "a.\"b\x01c\"", 4, "control character in quoted key"},
		{"DEL in quoted key", "a.\"b\x7fc\"", 4, "control character in quoted key"},
		{"invalid UTF-8 in quoted key", "a.\"b\xffc\"", 4, "invalid UTF-8 encoding"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseKeyPath(tc.path)
			if err == nil {
				t.Fatalf("ParseKeyPath(%q) = %q, want an error", tc.path, got)
			}
			if got != nil {
				t.Errorf("ParseKeyPath(%q) returned %q with an error", tc.path, got)
			}
			structured := requireErrorCategory(t, err, ErrorCategoryUnexpectedToken)
			if !structured.OffsetValid || structured.Offset != tc.pos {
				t.Errorf("Offset = (%d, %v), want (%d, true)", structured.Offset, structured.OffsetValid, tc.pos)
			}
			var positioned interface{ Pos() int }
			if !errors.As(err, &positioned) {
				t.Fatalf("error type = %T, want a Pos() int", err)
			}
			if positioned.Pos() != tc.pos {
				t.Errorf("Pos() = %d, want %d", positioned.Pos(), tc.pos)
			}
			if want := fmt.Sprintf("invalid key path at byte offset %d: %s", tc.pos, tc.reason); err.Error() != want {
				t.Errorf("Error() = %q, want %q", err.Error(), want)
			}
		})
	}
}

func TestParseKeyPathFeedsEditAPIs(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\nprice = 5\n", ModeCfx)

	parts, err := ParseKeyPath(`products[1]."name"`)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.ReplaceScalarPath(parts, String{S: "Screw"}); err != nil {
		t.Fatal(err)
	}
	node, err := doc.LookupPath(parts)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := node.Value(); !ok || got != (String{S: "Screw"}) {
		t.Fatalf("replaced value = (%v, %v)", got, ok)
	}

	parts, err = ParseKeyPath(`products[0].a\.b`)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.InsertAssignmentPath(parts, Int{I: 1}); err != nil {
		t.Fatal(err)
	}

	parts, err = ParseKeyPath(`products[1].name`)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.RemoveAssignmentPath(parts); err != nil {
		t.Fatal(err)
	}

	want := "[[products]]\nname = \"Hammer\"\n\"a.b\" = 1\n---\nprice = 5\n"
	if got := doc.String(); got != want {
		t.Fatalf("edited source:\n got  %q\n want %q", got, want)
	}
	parts, err = ParseKeyPath(`products[0]."a.b"`)
	if err != nil {
		t.Fatal(err)
	}
	node, err = doc.LookupPath(parts)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := node.Value(); !ok || got != (Int{I: 1}) {
		t.Fatalf("inserted value = (%v, %v)", got, ok)
	}
}
