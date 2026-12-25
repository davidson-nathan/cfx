package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/davidson-nathan/cfx/cmd/cfx/query"
)

// MergeConflictPolicy selects how unequal assignments at the same path are handled.
type MergeConflictPolicy string

const (
	MergeLast  MergeConflictPolicy = "last"
	MergeError MergeConflictPolicy = "error"
)

// MergeInput associates a document with its source path and byte count.
type MergeInput struct {
	Path     string
	Document *Document
	Bytes    int64
}

// Merge recursively combines documents and returns canonical encoded output.
// Inputs are treated as immutable. No output is returned unless all merging,
// assertion validation, representability checks, and encoding succeed.
func Merge(inputs []MergeInput, policy MergeConflictPolicy, format OutputFormat, limits Limits) ([]byte, error) {
	if len(inputs) < 2 {
		return nil, newError(KindValidation, "merge requires at least two inputs")
	}
	if policy == "" {
		policy = MergeLast
	}
	if policy != MergeLast && policy != MergeError {
		return nil, newError(KindValidation, "unknown merge conflict policy")
	}
	lim, err := mergeLimits(limits)
	if err != nil {
		return nil, err
	}
	var bytesRead, visited int64
	for _, in := range inputs {
		if in.Bytes < 0 || in.Document == nil || in.Document.Root.Kind != query.ObjectKind {
			return nil, mergeInputError(in.Path, "", "invalid merge input")
		}
		if !addWithin(&bytesRead, in.Bytes, lim.inputBytes) {
			return nil, mergeInputError(in.Path, "", "input-bytes limit exceeded")
		}
		if err := countTree(in.Document.Root, &visited, lim.visited, in.Path, ""); err != nil {
			return nil, err
		}
	}

	root := query.Object(map[string]query.Value{})
	assertions := make(map[string]string)
	for _, in := range inputs {
		var err error
		root, err = mergeValue(root, in.Document.Root, "", nil, in.Path, policy, assertions, in.Document.Assertions)
		if err != nil {
			return nil, err
		}
	}
	if err := countTree(root, &visited, lim.visited, inputs[len(inputs)-1].Path, ""); err != nil {
		return nil, err
	}
	doc := &Document{Root: root, Assertions: assertions}
	// CFX encoding validates assertion syntax, target existence, and type
	// compatibility even when the selected output dialect omits assertions.
	assertionLimits := limits
	assertionLimits.MaxOutputBytes = math.MaxInt64
	if _, err := EncodeCanonical(doc.Root, OutputCfx, doc.Assertions, assertionLimits, 0); err != nil {
		return nil, err
	}
	return EncodeCanonical(doc.Root, format, doc.Assertions, limits, 0)
}

type mergeLimitSet struct {
	inputBytes int64
	visited    int64
}

func mergeLimits(l Limits) (mergeLimitSet, error) {
	values := []struct {
		name string
		got  int64
		def  int64
	}{
		{"input-bytes", l.MaxInputBytes, 64 * 1024 * 1024},
		{"visited-elements", l.MaxTotalValues, 100_000},
		{"output-bytes", l.MaxOutputBytes, 64 * 1024 * 1024},
	}
	for _, v := range values {
		if v.got < 0 {
			return mergeLimitSet{}, newError(KindValidation, fmt.Sprintf("%s limit cannot be negative", v.name))
		}
		if v.got == 0 {
			v.got = v.def
		}
	}
	return mergeLimitSet{inputBytes: limitValue(l.MaxInputBytes, 64*1024*1024), visited: limitValue(l.MaxTotalValues, 100_000)}, nil
}

func limitValue(value, fallback int64) int64 {
	if value == 0 {
		return fallback
	}
	return value
}

func countTree(v query.Value, count *int64, limit int64, source, path string) error {
	if !addWithin(count, 1, limit) {
		return mergeInputError(source, path, "visited-elements limit exceeded")
	}
	switch v.Kind {
	case query.ObjectKind:
		for _, key := range query.Keys(v) {
			if err := countTree(v.Object[key], count, limit, source, joinPath(path, key)); err != nil {
				return err
			}
		}
	case query.ArrayKind:
		for i, child := range v.Array {
			if err := countTree(child, count, limit, source, joinIndex(path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

type assertionPathPart struct {
	key     string
	index   int
	isIndex bool
}

func mergeValue(old, incoming query.Value, path string, assertionPath []assertionPathPart, source string, policy MergeConflictPolicy, assertions, incomingAssertions map[string]string) (query.Value, error) {
	if old.Kind == query.ObjectKind && incoming.Kind == query.ObjectKind {
		out := make(map[string]query.Value, len(old.Object)+len(incoming.Object))
		for k, v := range old.Object {
			out[k] = v
		}
		for _, key := range query.Keys(incoming) {
			next := incoming.Object[key]
			existing, ok := out[key]
			childPath := joinPath(path, key)
			childAssertionPath := appendAssertionKey(assertionPath, key)
			if !ok {
				out[key] = next
				copySubtreeAssertions(assertions, incomingAssertions, childAssertionPath)
				continue
			}
			if existing.Kind == query.ObjectKind && next.Kind == query.ObjectKind {
				merged, err := mergeValue(existing, next, childPath, childAssertionPath, source, policy, assertions, incomingAssertions)
				if err != nil {
					return query.Value{}, err
				}
				out[key] = merged
				continue
			}
			equal := equalValue(existing, next)
			if !equal && policy == MergeError {
				return query.Value{}, mergeInputError(source, childPath, "conflicting assignments")
			}
			if !equal {
				deleteSubtreeAssertions(assertions, childAssertionPath)
				out[key] = next
				copySubtreeAssertions(assertions, incomingAssertions, childAssertionPath)
			} else {
				copySubtreeAssertions(assertions, incomingAssertions, childAssertionPath)
			}
		}
		return query.Object(out), nil
	}
	if equalValue(old, incoming) {
		copySubtreeAssertions(assertions, incomingAssertions, assertionPath)
		return old, nil
	}
	if policy == MergeError {
		return query.Value{}, mergeInputError(source, path, "conflicting assignments")
	}
	deleteSubtreeAssertions(assertions, assertionPath)
	copySubtreeAssertions(assertions, incomingAssertions, assertionPath)
	return incoming, nil
}

func equalValue(a, b query.Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case query.NullKind:
		return true
	case query.BoolKind:
		return a.Bool == b.Bool
	case query.StringKind:
		return a.String == b.String
	case query.NumberKind:
		if a.Number.Integer != b.Number.Integer {
			return false
		}
		if a.Number.Integer {
			return a.Number.Int == b.Number.Int
		}
		// Compare IEEE-754 bit patterns so signed zeroes remain distinct.
		return math.Float64bits(a.Number.Float) == math.Float64bits(b.Number.Float)
	case query.ArrayKind:
		if len(a.Array) != len(b.Array) {
			return false
		}
		for i := range a.Array {
			if !equalValue(a.Array[i], b.Array[i]) {
				return false
			}
		}
		return true
	case query.ObjectKind:
		if len(a.Object) != len(b.Object) {
			return false
		}
		for k, av := range a.Object {
			bv, ok := b.Object[k]
			if !ok || !equalValue(av, bv) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func copySubtreeAssertions(dst, src map[string]string, path []assertionPathPart) {
	for key, value := range src {
		if assertionAtOrBelow(key, path) {
			dst[key] = value
		}
	}
}

func deleteSubtreeAssertions(assertions map[string]string, path []assertionPathPart) {
	for key := range assertions {
		if assertionAtOrBelow(key, path) {
			delete(assertions, key)
		}
	}
}

func assertionAtOrBelow(assertion string, path []assertionPathPart) bool {
	parts, ok := parseAssertionPathParts(assertion)
	if !ok || len(parts) < len(path) {
		return false
	}
	for i, part := range path {
		if parts[i] != part {
			return false
		}
	}
	return true
}

func appendAssertionKey(path []assertionPathPart, key string) []assertionPathPart {
	result := append([]assertionPathPart(nil), path...)
	return append(result, assertionPathPart{key: key})
}

func parseAssertionPathParts(path string) ([]assertionPathPart, bool) {
	var parts []assertionPathPart
	for pos := 0; pos < len(path); {
		if path[pos] == '"' {
			start := pos
			pos++
			for pos < len(path) {
				if path[pos] == '\\' {
					pos += 2
					continue
				}
				if path[pos] == '"' {
					pos++
					break
				}
				pos++
			}
			if pos > len(path) || pos == len(path) && path[pos-1] != '"' {
				return nil, false
			}
			key, err := strconv.Unquote(path[start:pos])
			if err != nil || key == "" {
				return nil, false
			}
			parts = append(parts, assertionPathPart{key: key})
		} else {
			start := pos
			for pos < len(path) && path[pos] != '.' && path[pos] != '[' {
				pos++
			}
			if start == pos {
				return nil, false
			}
			parts = append(parts, assertionPathPart{key: path[start:pos]})
		}
		for pos < len(path) && path[pos] == '[' {
			end := strings.IndexByte(path[pos:], ']')
			if end < 0 || end == 1 {
				return nil, false
			}
			end += pos
			index, err := strconv.Atoi(path[pos+1 : end])
			if err != nil || index < 0 {
				return nil, false
			}
			parts = append(parts, assertionPathPart{index: index, isIndex: true})
			pos = end + 1
		}
		if pos < len(path) {
			if path[pos] != '.' {
				return nil, false
			}
			pos++
			if pos == len(path) {
				return nil, false
			}
		}
	}
	return parts, true
}

func addWithin(total *int64, value, limit int64) bool {
	if value < 0 || *total > math.MaxInt64-value || *total+value > limit {
		return false
	}
	*total += value
	return true
}

func mergeInputError(source, path, message string) error {
	if source != "" {
		message = fmt.Sprintf("%s: %s", source, message)
	}
	return &Error{Kind: KindValidation, Path: path, Message: message, Index: -1}
}
