package diff

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/nathansandev/cfx/cfxq/config"
	"github.com/nathansandev/cfx/cfxq/query"
)

func document(t *testing.T, source string, mode config.Mode) *config.Document {
	t.Helper()
	d, err := config.ParseString(source, mode, config.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		name, left, right string
		want              []Change
	}{
		{"equal", "# comment\na = 1\nb = true\n", "b=true\na=1\n", []Change{}},
		{"numbers", "a = 1\nb = 0.0\nc = 9223372036854775807\n", "a = 1.0\nb = -0.0\nc = 9223372036854775806\n", []Change{
			{Kind: "value", Op: "replace", Path: []any{"a"}, Before: Value{"integer", "1"}, After: Value{"float", "3ff0000000000000"}},
			{Kind: "value", Op: "replace", Path: []any{"b"}, Before: Value{"float", "0000000000000000"}, After: Value{"float", "8000000000000000"}},
			{Kind: "value", Op: "replace", Path: []any{"c"}, Before: Value{"integer", "9223372036854775807"}, After: Value{"integer", "9223372036854775806"}},
		}},
		{"null and missing", "a = null\n", "b = null\n", []Change{
			{Kind: "value", Op: "remove", Path: []any{"a"}, Before: Value{"null", nil}},
			{Kind: "value", Op: "add", Path: []any{"b"}, After: Value{"null", nil}},
		}},
		{"assertions and quoted keys", "\"a.b\":int = 1\n\"[0]\":bool = true\n[a]\nb:string = \"x\"\n", "\"a.b\" = 1\n\"[0]\" = true\n[a]\nb = \"x\"\n", []Change{
			{Kind: "assertion", Op: "remove", Path: []any{"[0]"}, Before: "bool"},
			{Kind: "assertion", Op: "remove", Path: []any{"a", "b"}, Before: "string"},
			{Kind: "assertion", Op: "remove", Path: []any{"a.b"}, Before: "int"},
		}},
		{"array order", "a = [1, 2]\n", "a = [2, 1, 3]\n", []Change{
			{Kind: "value", Op: "replace", Path: []any{"a", 0}, Before: Value{"integer", "1"}, After: Value{"integer", "2"}},
			{Kind: "value", Op: "replace", Path: []any{"a", 1}, Before: Value{"integer", "2"}, After: Value{"integer", "1"}},
			{Kind: "value", Op: "add", Path: []any{"a", 2}, After: Value{"integer", "3"}},
		}},
		{"indexed assertion", "[[items]]\nname:string = \"x\"\n", "[[items]]\nname = \"x\"\n", []Change{
			{Kind: "assertion", Op: "remove", Path: []any{"items", 0, "name"}, Before: "string"},
		}},
		{"subtree", "", "[server]\nport:int = 80\n", []Change{
			{Kind: "value", Op: "add", Path: []any{"server"}, After: Value{"table", map[string]Value{"port": {"integer", "80"}}}},
			{Kind: "assertion", Op: "add", Path: []any{"server", "port"}, After: "int"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := document(t, tc.left, config.ModeCfx), document(t, tc.right, config.ModeCfx)
			got, err := Compare(a, b, Limits{Visited: 10000, Changes: 100})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Changes, tc.want) {
				t.Fatalf("got %#v\nwant %#v", got.Changes, tc.want)
			}
			first, _ := json.Marshal(got)
			for i := 0; i < 10; i++ {
				next, err := Compare(a, b, Limits{10000, 100})
				if err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(next)
				if string(data) != string(first) {
					t.Fatal("unstable report")
				}
			}
		})
	}
}

func TestLimitsAndNonFinite(t *testing.T) {
	a, b := document(t, "a = 1", config.ModeCfx), document(t, "a = 2\nb = 3", config.ModeCfx)
	for _, limits := range []Limits{{1, 100}, {100, 1}} {
		if _, err := Compare(a, b, limits); err == nil {
			t.Fatalf("ignored %+v", limits)
		}
	}
	b.Root = query.Object(map[string]query.Value{"a": query.Float(math.Inf(1))})
	if _, err := Compare(a, b, Limits{100, 100}); err == nil || !strings.Contains(err.Error(), "non-finite") {
		t.Fatalf("nonfinite: %v", err)
	}
	if got := HumanPath([]any{"a.b", "[0]", "a\"b", 12}); got != `$["a.b"]["[0]"]["a\"b"][12]` {
		t.Fatalf("path: %s", got)
	}
}
