package cfx

import (
	"errors"
	"fmt"
	"maps"
	"math"
)

// ValueKind represents the kind of a Value.
type ValueKind int

const (
	// KindString represents a quoted string value.
	KindString ValueKind = iota

	// KindInt represents a base-10 integer value.
	KindInt

	// KindFloat represents a base-10 floating-point value.
	KindFloat

	// KindBool represents a boolean value (true or false).
	KindBool

	// KindNull represents the null value.
	KindNull

	// KindArray represents an ordered collection of values.
	KindArray

	// KindTable represents a key-value mapping (section or inline table).
	KindTable
)

// String returns the stable lowercase value-kind identifier. The textual names,
// rather than the historical integer ordinals, are the portable form.
func (t ValueKind) String() string {
	switch t {
	case KindString:
		return "string"
	case KindInt:
		return "integer"
	case KindFloat:
		return "float"
	case KindBool:
		return "boolean"
	case KindNull:
		return "null"
	case KindArray:
		return "array"
	case KindTable:
		return "table"
	default:
		return "unknown"
	}
}

// Value is the interface implemented by all concrete value types.
type Value interface {
	Kind() ValueKind
}

// String represents a string value.
type String struct{ S string }

// Kind returns KindString.
func (String) Kind() ValueKind { return KindString }

// Int represents an integer value.
type Int struct{ I int64 }

// Kind returns KindInt.
func (Int) Kind() ValueKind { return KindInt }

// Float represents a floating-point value.
type Float struct{ F float64 }

// Kind returns KindFloat.
func (Float) Kind() ValueKind { return KindFloat }

// Bool represents a boolean value.
type Bool struct{ B bool }

// Kind returns KindBool.
func (Bool) Kind() ValueKind { return KindBool }

// Null represents a null value.
type Null struct{}

// Kind returns KindNull.
func (Null) Kind() ValueKind { return KindNull }

// Array represents an ordered collection of values.
type Array struct{ V []Value }

// Kind returns KindArray.
func (Array) Kind() ValueKind { return KindArray }

// TableValue wraps a Table so it can be stored as a Value.
type TableValue struct{ T Table }

// Kind returns KindTable.
func (TableValue) Kind() ValueKind { return KindTable }

// Table is a map of string keys to values.
type Table map[string]Value

// GetString returns the string value at key and true, or ("", false) if the
// key is absent or not a string.
func (t Table) GetString(key string) (string, bool) {
	v, ok := t[key]
	if !ok {
		return "", false
	}
	s, ok := v.(String)
	return s.S, ok
}

// GetInt returns the int64 value at key and true, or (0, false) if the key is
// absent or not an integer.
func (t Table) GetInt(key string) (int64, bool) {
	v, ok := t[key]
	if !ok {
		return 0, false
	}
	n, ok := v.(Int)
	return n.I, ok
}

// GetFloat returns the float64 value at key and true, or (0, false) if the
// key is absent or not a float.
func (t Table) GetFloat(key string) (float64, bool) {
	v, ok := t[key]
	if !ok {
		return 0, false
	}
	f, ok := v.(Float)
	return f.F, ok
}

// GetBool returns the boolean value at key and true, or (false, false) if the
// key is absent or not a boolean.
func (t Table) GetBool(key string) (bool, bool) {
	v, ok := t[key]
	if !ok {
		return false, false
	}
	b, ok := v.(Bool)
	return b.B, ok
}

// GetTable returns the sub-table at key and true. Returns (nil, false) if the
// key is absent or not a table.
func (t Table) GetTable(key string) (Table, bool) {
	v, ok := t[key]
	if !ok {
		return nil, false
	}
	tv, ok := v.(TableValue)
	if ok {
		return tv.T, true
	}
	return nil, false
}

// GetArray returns the array value at key and true, or (nil, false) if the
// key is absent or not an array.
func (t Table) GetArray(key string) ([]Value, bool) {
	v, ok := t[key]
	if !ok {
		return nil, false
	}
	a, ok := v.(Array)
	return a.V, ok
}

// Path traverses dotted table and zero-based array-index components and returns
// the value at the leaf. Returns (nil, false) if an intermediate component is
// missing or has the wrong value kind.
func (t Table) Path(dotpath string) (Value, bool) {
	if dotpath == "" {
		return nil, false
	}
	parts, ok := parsePublicPath(dotpath)
	if !ok {
		return nil, false
	}
	return lookupInternalPath(t, parts)
}

// SplitPath splits a dotted path and bracketed array indexes into components.
func SplitPath(path string) []string {
	return splitPublicPath(path)
}

// Config holds the values parsed from CONF, INI, or CFX input.
// Assertions contains normalized CFX assertion names keyed by dotted and
// indexed semantic paths. Quote a component containing a dot or an opening
// bracket as a CFX basic string to distinguish it from path syntax.
type Config struct {
	Root       Table
	Assertions map[string]string

	// Closed tables were introduced by inline assignments. Their paths are
	// retained so Marshal can preserve their assignment syntax.
	closedTables map[string]bool
}

// Assertion returns the normalized assertion attached to path.
func (d *Config) Assertion(path string) (string, bool) {
	if d == nil {
		return "", false
	}
	parts, ok := parseAssertionPath(path)
	if !ok || len(parts) == 0 {
		return "", false
	}
	if value, ok := d.Assertions[path]; ok {
		return value, true
	}
	value, ok := d.Assertions[assertionPath(parts)]
	return value, ok
}

func cloneConfig(src *Config) *Config {
	if src == nil {
		return nil
	}
	dst := &Config{
		Root:         cloneTable(src.Root),
		Assertions:   make(map[string]string, len(src.Assertions)),
		closedTables: maps.Clone(src.closedTables),
	}
	for key, value := range src.Assertions {
		dst.Assertions[key] = value
	}
	return dst
}

func cloneTable(src Table) Table {
	if src == nil {
		return nil
	}
	dst := make(Table, len(src))
	for key, value := range src {
		dst[key] = cloneValue(value)
	}
	return dst
}

func cloneValue(value Value) Value {
	switch v := value.(type) {
	case String:
		return v
	case Int:
		return v
	case Float:
		return v
	case Bool:
		return v
	case Null:
		return v
	case Array:
		values := make([]Value, len(v.V))
		for i, child := range v.V {
			values[i] = cloneValue(child)
		}
		return Array{V: values}
	case TableValue:
		return TableValue{T: cloneTable(v.T)}
	default:
		return value
	}
}

// ValueEqual implements the language-neutral recursive, type-sensitive value
// comparison. Float comparison uses IEEE-754 bit patterns, so signed zeroes
// remain distinct.
func ValueEqual(a, b Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	switch av := a.(type) {
	case String:
		bv, ok := b.(String)
		return ok && av.S == bv.S
	case Int:
		bv, ok := b.(Int)
		return ok && av.I == bv.I
	case Float:
		bv, ok := b.(Float)
		return ok && math.Float64bits(av.F) == math.Float64bits(bv.F)
	case Bool:
		bv, ok := b.(Bool)
		return ok && av.B == bv.B
	case Null:
		_, ok := b.(Null)
		return ok
	case Array:
		bv, ok := b.(Array)
		if !ok || len(av.V) != len(bv.V) {
			return false
		}
		for i := range av.V {
			if !ValueEqual(av.V[i], bv.V[i]) {
				return false
			}
		}
		return true
	case TableValue:
		bv, ok := b.(TableValue)
		if !ok || len(av.T) != len(bv.T) {
			return false
		}
		for key, value := range av.T {
			other, exists := bv.T[key]
			if !exists || !ValueEqual(value, other) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// ConfigEqual compares semantic projections, including normalized CFX
// assertion metadata, while ignoring source trivia and representation.
func ConfigEqual(a, b *Config) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if !ValueEqual(TableValue{T: a.Root}, TableValue{T: b.Root}) {
		return false
	}
	if len(a.Assertions) != len(b.Assertions) {
		return false
	}
	for path, assertion := range a.Assertions {
		if b.Assertions[path] != assertion {
			return false
		}
	}
	return true
}

// Equal reports semantic equality of two snapshots.
func (d *Config) Equal(other *Config) bool {
	return ConfigEqual(d, other)
}

// ParseAssertionPath decodes a canonical assertion path into string keys and
// integer indexes. Quoted keys retain their decoded spelling.
func ParseAssertionPath(path string) ([]any, error) {
	parts, ok := parseAssertionPath(path)
	if !ok {
		return nil, fmt.Errorf("invalid assertion path %q", path)
	}
	result := make([]any, 0, len(parts))
	for _, part := range parts {
		if index, ok := pathIndexComponent(part); ok {
			result = append(result, index)
		} else {
			result = append(result, part)
		}
	}
	return result, nil
}

// valueAssignmentOverhead is the number of bytes the document parser needs
// around a value to hold it as the assignment "k = <value>\n".
const valueAssignmentOverhead = len("k = ") + 1

// ParseValue parses text as exactly one CFX value. It is the string form of
// ParseValueBytes.
func ParseValue(text string, opts Options) (Value, error) {
	return ParseValueBytes([]byte(text), opts)
}

// ParseValueBytes parses data as exactly one CFX value.
//
// The input is the value of an assignment on its own: one string, integer,
// float, boolean, null, array, or inline table literal, under the same grammar
// and resource limits as the value of a parsed assignment. Horizontal
// whitespace and block comments may precede it, and whitespace, line endings,
// and comments may follow it. Anything else after the value, including a
// second statement, is rejected. MaxInputBytes is measured against the size of
// the assignment "k = <value>\n" that would hold the value.
//
// opts.Mode must be ModeCfx. CONF and INI values are plain strings, so those
// modes fail with ErrorCategoryUnsupportedRepresentation, and ModeAuto fails
// with ErrorCategoryInvalidMode.
//
// A failure is an *Error carrying the category and the position of the
// problem. Its message never quotes the input, so a value that is a secret is
// not repeated in diagnostics.
func ParseValueBytes(data []byte, opts Options) (Value, error) {
	switch opts.Mode {
	case ModeCfx:
	case ModeConf, ModeIni:
		return nil, &Error{Category: ErrorCategoryUnsupportedRepresentation,
			Message: "typed values are supported only in CFX mode; CONF and INI values are plain strings"}
	case ModeAuto:
		return nil, &Error{Category: ErrorCategoryInvalidMode,
			Message: "typed value parsing requires a concrete mode"}
	default:
		return nil, &Error{Category: ErrorCategoryInvalidMode,
			Message: fmt.Sprintf("invalid syntax mode %d", opts.Mode)}
	}
	lim, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	if int64(len(data))+int64(valueAssignmentOverhead) > lim.inputBytes {
		return nil, valueInputLimitError(data, lim.inputBytes)
	}
	// Apply the source rules the document parser applies before parsing, so
	// a value accepted here is also valid as the value of an assignment.
	if err := validateUTF8(data, ""); err != nil {
		return nil, err
	}
	if err := validateLineEndings(data, ""); err != nil {
		return nil, err
	}
	d := &SyntaxDocument{
		source:   data,
		mode:     ModeCfx,
		limits:   lim,
		semantic: &Config{Root: make(Table), Assertions: make(map[string]string)},
	}
	d.initState()
	d.tokens = lexCFX(data, "")
	for _, tok := range d.tokens {
		if tok.Kind == SyntaxTokenComment {
			if err := d.validateCFXComment(tok.Start, tok.End); err != nil {
				return nil, err
			}
		}
	}
	p := &cfxParser{d: d, tokens: d.tokens, openArrays: make(map[string]bool)}
	if err := p.skipInlineTrivia(nil); err != nil {
		return nil, valueFailure(d, err)
	}
	value, _, err := p.parseValue(0)
	if err != nil {
		return nil, valueFailure(d, err)
	}
	// Parsing the value outside a statement keeps a following token from
	// being absorbed into it, so the whole remainder must be trivia.
	p.skipFullTrivia(nil)
	if tok := p.peek(); tok.Kind != SyntaxTokenEOF {
		return nil, d.errAt(ErrorCategoryUnexpectedToken, tok.Start,
			"unexpected content after the value")
	}
	return value, nil
}

// valueInputLimitError reports the first value byte beyond limit. The
// assignment overhead has already consumed the preceding bytes of the limit.
func valueInputLimitError(data []byte, limit int64) error {
	offset := int(limit) - valueAssignmentOverhead
	if offset < 0 {
		offset = 0
	}
	if offset > len(data) {
		offset = len(data)
	}
	p := makePosition(data, offset)
	return &Error{
		Category:    ErrorCategoryResourceLimit,
		Offset:      p.Offset,
		OffsetValid: true,
		Line:        p.Line,
		Column:      p.Column,
		Position:    &p,
		Message:     fmt.Sprintf("input exceeds limit of %d bytes", limit),
	}
}

// valueFailure returns a copy of a parser failure whose message is derived
// from its category. The parser quotes the offending token for escapes,
// numbers, and duplicate keys, and a value may be a secret, so only the
// position of the problem is reported.
func valueFailure(d *SyntaxDocument, err error) error {
	var structured *Error
	if !errors.As(err, &structured) {
		return &Error{Category: ErrorCategoryUnexpectedToken, Message: "invalid CFX value"}
	}
	out := *structured
	out.Cause = nil
	out.Message = valueFailureMessage(d, structured)
	return &out
}

func valueFailureMessage(d *SyntaxDocument, failure *Error) string {
	switch failure.Category {
	case ErrorCategoryUnexpectedToken:
		return unexpectedTokenMessage(d, failure.Offset)
	case ErrorCategoryInvalidKey:
		return "invalid key in inline table"
	case ErrorCategoryInvalidString:
		return "invalid string literal"
	case ErrorCategoryInvalidEscape:
		return "invalid escape sequence in string literal"
	case ErrorCategoryInvalidUTF8:
		return "invalid UTF-8 encoding"
	case ErrorCategoryInvalidNumber:
		return "invalid number literal"
	case ErrorCategoryIntegerOverflow:
		return "integer literal overflows int64"
	case ErrorCategoryFloatUnderflow:
		return "float literal underflows binary64"
	case ErrorCategoryNonFiniteFloat:
		return "non-finite float literal is not a CFX value"
	case ErrorCategoryDuplicateKey:
		return "duplicate key in inline table"
	case ErrorCategoryResourceLimit:
		// A limit diagnostic is fixed text plus the configured limit.
		return failure.Message
	default:
		return "invalid CFX value"
	}
}

// unexpectedTokenMessage distinguishes a value that never started from a
// token that is misplaced inside one.
func unexpectedTokenMessage(d *SyntaxDocument, offset int) string {
	leading := true
	for _, tok := range d.tokens {
		if tok.Start >= offset {
			if tok.Kind == SyntaxTokenError {
				return "invalid token in value"
			}
			break
		}
		switch tok.Kind {
		case SyntaxTokenWhitespace, SyntaxTokenNewline, SyntaxTokenComment:
		default:
			leading = false
		}
	}
	if leading {
		return "expected a value"
	}
	return "unexpected token in value"
}
