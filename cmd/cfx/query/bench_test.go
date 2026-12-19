package query

import (
	"strings"
	"testing"
)

func benchmarkParse(b *testing.B, src string) {
	b.Helper()
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Parse(src, Limits{}); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkEvaluate(b *testing.B, src string, input Value) {
	b.Helper()
	program, err := Parse(src, Limits{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := program.Evaluate(input); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseLongPipe(b *testing.B) {
	benchmarkParse(b, strings.Repeat("empty | ", 10000)+"empty")
}

func BenchmarkParseLongAdd(b *testing.B) {
	benchmarkParse(b, strings.Repeat("1 + ", 10000)+"1")
}

func BenchmarkEvalLongPipe(b *testing.B) {
	benchmarkEvaluate(b, strings.Repeat("empty | ", 10000)+"empty", Null())
}

func BenchmarkEvalLongAdd(b *testing.B) {
	benchmarkEvaluate(b, strings.Repeat("1 + ", 10000)+"1", Null())
}

func BenchmarkEvalNestedPaths(b *testing.B) {
	input := Object(map[string]Value{
		"a": Object(map[string]Value{
			"b": Object(map[string]Value{
				"c": Object(map[string]Value{
					"d": Object(map[string]Value{"e": Integer(1)}),
				}),
			}),
		}),
	})
	benchmarkEvaluate(b, ".a.b.c.d.e", input)
}

func BenchmarkEvalIteration(b *testing.B) {
	input := Object(map[string]Value{"items": Array(Integer(1), Integer(2), Integer(3), Integer(4))})
	benchmarkEvaluate(b, ".items[]", input)
}

func BenchmarkEvalMapSelect(b *testing.B) {
	benchmarkEvaluate(b, "map(select(. > 5))", Array(Integer(1), Integer(6), Integer(10), Integer(2), Integer(8)))
}

func BenchmarkEvalSortObject(b *testing.B) {
	input := Array(
		Object(map[string]Value{"delta": Integer(4), "alpha": Integer(1)}),
		Object(map[string]Value{"gamma": Integer(3), "beta": Integer(2)}),
		Object(map[string]Value{"epsilon": Integer(5)}),
	)
	benchmarkEvaluate(b, "sort", input)
}

func BenchmarkCompareNumbers(b *testing.B) {
	left, right := Integer(9007199254740993), Float(9007199254740992)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if compareNumbers(left.Number, right.Number) <= 0 {
			b.Fatal("numeric comparison lost integer precision")
		}
	}
}

func BenchmarkStringOperations(b *testing.B) {
	input := String(strings.Repeat("café🙂", 128))
	program, err := Parse("length", Limits{})
	if err != nil {
		b.Fatal(err)
	}
	reverse, err := Parse("reverse", Limits{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := program.Evaluate(input); err != nil {
			b.Fatal(err)
		}
		if _, err := reverse.Evaluate(input); err != nil {
			b.Fatal(err)
		}
	}
}
