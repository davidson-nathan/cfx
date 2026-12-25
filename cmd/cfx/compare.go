package main

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/davidson-nathan/cfx/cmd/cfx/config"
	"github.com/davidson-nathan/cfx/cmd/cfx/query"
	cfx "github.com/davidson-nathan/cfx/go"
)

// diffLimits bounds comparison work and the number of reported changes.
type diffLimits struct{ Visited, Changes int64 }

// diffValue is the lossless JSON representation of a configuration value.
type diffValue struct {
	Kind  string `json:"kind"`
	Value any    `json:"value"`
}

// diffChange describes a value or assertion change. A nil side is absent.
type diffChange struct {
	Kind   string `json:"kind"`
	Op     string `json:"op"`
	Path   []any  `json:"path"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

type diffResult struct {
	Version int          `json:"version"`
	Changes []diffChange `json:"changes"`
}

type comparison struct {
	limits  diffLimits
	visited int64
	changes []diffChange
}

func (c *comparison) visit() error {
	c.visited++
	if c.visited > c.limits.Visited {
		return fmt.Errorf("diff visited-elements limit exceeded")
	}
	return nil
}

func (c *comparison) add(change diffChange) error {
	if int64(len(c.changes)) >= c.limits.Changes {
		return fmt.Errorf("diff results limit exceeded")
	}
	c.changes = append(c.changes, change)
	return nil
}

func diffChild(path []any, part any) []any {
	p := make([]any, len(path)+1)
	copy(p, path)
	p[len(path)] = part
	return p
}

func diffKeys(a, b map[string]query.Value) []string {
	set := make(map[string]struct{}, len(a)+len(b))
	for k := range a {
		set[k] = struct{}{}
	}
	for k := range b {
		set[k] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// encode also charges traversal for entire added, removed or replaced subtrees.
func (c *comparison) encode(v query.Value) (diffValue, error) {
	if err := c.visit(); err != nil {
		return diffValue{}, err
	}
	switch v.Kind {
	case query.NullKind:
		return diffValue{"null", nil}, nil
	case query.BoolKind:
		return diffValue{"boolean", v.Bool}, nil
	case query.StringKind:
		return diffValue{"string", v.String}, nil
	case query.NumberKind:
		if v.Number.Integer {
			return diffValue{"integer", strconv.FormatInt(v.Number.Int, 10)}, nil
		}
		if math.IsInf(v.Number.Float, 0) || math.IsNaN(v.Number.Float) {
			return diffValue{}, fmt.Errorf("non-finite float")
		}
		return diffValue{"float", fmt.Sprintf("%016x", math.Float64bits(v.Number.Float))}, nil
	case query.ArrayKind:
		out := make([]diffValue, len(v.Array))
		for i, x := range v.Array {
			y, err := c.encode(x)
			if err != nil {
				return diffValue{}, err
			}
			out[i] = y
		}
		return diffValue{"array", out}, nil
	case query.ObjectKind:
		out := make(map[string]diffValue, len(v.Object))
		for _, k := range query.Keys(v) {
			y, err := c.encode(v.Object[k])
			if err != nil {
				return diffValue{}, err
			}
			out[k] = y
		}
		return diffValue{"table", out}, nil
	default:
		return diffValue{}, fmt.Errorf("unsupported value kind %d", v.Kind)
	}
}

func (c *comparison) change(path []any, a query.Value, aOK bool, b query.Value, bOK bool) error {
	ch := diffChange{Kind: "value", Path: path, Op: "replace"}
	if !aOK {
		ch.Op = "add"
	}
	if !bOK {
		ch.Op = "remove"
	}
	if aOK {
		v, err := c.encode(a)
		if err != nil {
			return err
		}
		ch.Before = v
	}
	if bOK {
		v, err := c.encode(b)
		if err != nil {
			return err
		}
		ch.After = v
	}
	return c.add(ch)
}

func (c *comparison) compare(path []any, a, b query.Value) error {
	if err := c.visit(); err != nil {
		return err
	}
	if a.Kind != b.Kind {
		return c.change(path, a, true, b, true)
	}
	switch a.Kind {
	case query.ObjectKind:
		for _, k := range diffKeys(a.Object, b.Object) {
			x, ax := a.Object[k]
			y, by := b.Object[k]
			p := diffChild(path, k)
			if !ax || !by {
				if err := c.change(p, x, ax, y, by); err != nil {
					return err
				}
			} else if err := c.compare(p, x, y); err != nil {
				return err
			}
		}
	case query.ArrayKind:
		n := len(a.Array)
		if len(b.Array) > n {
			n = len(b.Array)
		}
		for i := 0; i < n; i++ {
			p := diffChild(path, i)
			if i >= len(a.Array) {
				if err := c.change(p, query.Value{}, false, b.Array[i], true); err != nil {
					return err
				}
			} else if i >= len(b.Array) {
				if err := c.change(p, a.Array[i], true, query.Value{}, false); err != nil {
					return err
				}
			} else if err := c.compare(p, a.Array[i], b.Array[i]); err != nil {
				return err
			}
		}
	default:
		av, err := c.encode(a)
		if err != nil {
			return err
		}
		bv, err := c.encode(b)
		if err != nil {
			return err
		}
		if av.Kind != bv.Kind || av.Value != bv.Value {
			return c.change(path, a, true, b, true)
		}
	}
	return nil
}

func comparePath(a, b []any) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		x, xs := a[i].(string)
		y, ys := b[i].(string)
		if xs && ys {
			if x < y {
				return -1
			}
			if x > y {
				return 1
			}
			continue
		}
		if xs {
			return -1
		}
		if ys {
			return 1
		}
		xi, yi := a[i].(int), b[i].(int)
		if xi < yi {
			return -1
		}
		if xi > yi {
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

// compareDocuments reports changes in deterministic path order. Inputs are never modified.
func compareDocuments(a, b *config.Document, limits diffLimits) (diffResult, error) {
	if a == nil || b == nil {
		return diffResult{}, fmt.Errorf("nil document")
	}
	if limits.Visited <= 0 || limits.Changes <= 0 {
		return diffResult{}, fmt.Errorf("positive diff limits required")
	}
	c := comparison{limits: limits, changes: []diffChange{}}
	if err := c.compare([]any{}, a.Root, b.Root); err != nil {
		return diffResult{}, err
	}
	paths := make(map[string]struct{}, len(a.Assertions)+len(b.Assertions))
	for k := range a.Assertions {
		paths[k] = struct{}{}
	}
	for k := range b.Assertions {
		paths[k] = struct{}{}
	}
	// Sorting also makes limit errors deterministic.
	ordered := make([]string, 0, len(paths))
	for k := range paths {
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)
	for _, k := range ordered {
		if err := c.visit(); err != nil {
			return diffResult{}, err
		}
		x, ax := a.Assertions[k]
		y, by := b.Assertions[k]
		x, y = strings.ToLower(x), strings.ToLower(y)
		if ax && by && x == y {
			continue
		}
		p, err := cfx.ParseAssertionPath(k)
		if err != nil {
			return diffResult{}, err
		}
		ch := diffChange{Kind: "assertion", Op: "replace", Path: p}
		if ax {
			ch.Before = x
		} else {
			ch.Op = "add"
		}
		if by {
			ch.After = y
		} else {
			ch.Op = "remove"
		}
		if err := c.add(ch); err != nil {
			return diffResult{}, err
		}
	}
	sort.Slice(c.changes, func(i, j int) bool {
		a, b := c.changes[i], c.changes[j]
		if n := comparePath(a.Path, b.Path); n != 0 {
			return n < 0
		}
		return a.Kind < b.Kind
	})
	return diffResult{Version: 1, Changes: c.changes}, nil
}

// humanDiffPath renders keys and indexes without disclosing values.
func humanDiffPath(path []any) string {
	var b strings.Builder
	b.WriteByte('$')
	for _, part := range path {
		switch p := part.(type) {
		case string:
			data, _ := json.Marshal(p)
			fmt.Fprintf(&b, "[%s]", data)
		case int:
			fmt.Fprintf(&b, "[%d]", p)
		}
	}
	return b.String()
}
