package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/davidson-nathan/cfx/cmd/cfx/config"
	"github.com/davidson-nathan/cfx/cmd/cfx/internal/safewrite"
	"github.com/davidson-nathan/cfx/cmd/cfx/query"
	cfx "github.com/davidson-nathan/cfx/go"
)

const setUsage = `Usage: cfx set [OPTIONS] PATH KEY VALUE

Set one assignment in a CONF, INI, or CFX document. An existing scalar
assignment is replaced in place; a missing assignment is inserted under an
existing parent. PATH is a file path or - for stdin. Stdin requires a concrete
mode.

Options:
  -m, --mode MODE         auto | conf | ini | cfx (default auto)
      --write             atomically replace PATH instead of printing the result
  -l, --limit NAME=VALUE  override input-bytes, output-bytes, or string-bytes
  -h, --help              print this help

VALUE is one CFX literal in CFX mode and a plain string in CONF and INI mode.
Use -- before positional arguments beginning with a dash.

Exit statuses: 0 success, 1 processing failure, 2 usage error.
`

const deleteUsage = `Usage: cfx delete [OPTIONS] PATH KEY

Delete one assignment from a CONF, INI, or CFX document. Only assignments can
be deleted; delete a section's assignments instead of the section. PATH is a
file path or - for stdin, and stdin requires a concrete mode.

Options:
  -m, --mode MODE         auto | conf | ini | cfx (default auto)
      --write             atomically replace PATH instead of printing the result
  -l, --limit NAME=VALUE  override input-bytes, output-bytes, or string-bytes
  -h, --help              print this help

Use -- before positional arguments beginning with a dash.

Exit statuses: 0 success, 1 processing failure, 2 usage error.
`

type editOptions struct {
	mode   config.Mode
	write  bool
	limits query.Limits
}

func runSet(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runEdit("set", setUsage, args, stdin, stdout, stderr)
}

func runDelete(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runEdit("delete", deleteUsage, args, stdin, stdout, stderr)
}

// runEdit implements both commands because they share flags, input handling,
// and verification. They differ only in the number of positionals and the edit
// they apply.
func runEdit(command, usageText string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, positionals, help, err := parseEditArgs(args)
	if help && err == nil {
		if err := writeAll(stdout, []byte(usageText)); err != nil {
			_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", err)
			return 1
		}
		return 0
	}
	if err == nil {
		err = checkEditPositionals(command, positionals)
	}
	if err != nil {
		printEditError(stderr, err)
		_, _ = fmt.Fprintf(stderr, "Try 'cfx %s --help' for usage.\n", command)
		return 2
	}
	path, key := positionals[0], positionals[1]
	valueText := ""
	if command == "set" {
		valueText = positionals[2]
	}
	if opts.write && config.IsStdinPath(path) {
		_, _ = fmt.Fprintf(stderr, "cfx: --write requires a file path, not stdin\nTry 'cfx %s --help' for usage.\n", command)
		return 2
	}
	mode, err := config.ResolveInputMode(opts.mode, path, false)
	if err != nil {
		// The mode comes from flags and the path, so a failure here is a
		// usage error rather than a document-processing failure.
		printEditError(stderr, err)
		_, _ = fmt.Fprintf(stderr, "Try 'cfx %s --help' for usage.\n", command)
		return 2
	}
	cfxMode, err := mode.ToCFX()
	if err != nil {
		printEditError(stderr, err)
		_, _ = fmt.Fprintf(stderr, "Try 'cfx %s --help' for usage.\n", command)
		return 2
	}
	cfxOpts := cfx.Options{
		Mode:           cfxMode,
		MaxInputBytes:  opts.limits.InputBytes,
		MaxStringBytes: opts.limits.StringBytes,
		MaxOutputBytes: opts.limits.OutputBytes,
	}

	data, err := readEditInput(path, stdin, opts.limits.InputBytes)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: input error: %v\n", err)
		return 1
	}
	doc, err := cfx.ParseSyntaxBytes(data, cfxOpts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\n", err)
		return 1
	}
	parts, err := cfx.ParseKeyPath(key)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\n", err)
		return 1
	}

	before := doc.Values()
	// The edit APIs normalize bare decimal array indexes internally. Use the
	// same components for verification so it compares the edited location
	// instead of the whole array.
	parts = normalizeEditParts(before.Root, parts)
	var want cfx.Value
	if command == "set" {
		if cfxMode == cfx.ModeCfx {
			want, err = cfx.ParseValue(valueText, cfxOpts)
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "cfx: invalid VALUE: %v\n", err)
				return 1
			}
		} else {
			// CONF and INI values are raw strings; the text is not a CFX
			// literal, so quotes and escapes stay literal.
			want = cfx.String{S: valueText}
		}
	}

	if command == "set" {
		err = applySet(doc, before.Root, parts, want)
	} else {
		err = applyDelete(doc, parts)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\n", err)
		return 1
	}

	rendered, err := verifyEdit(command, parts, want, before, doc, cfxOpts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\n", err)
		return 1
	}
	if !opts.write {
		if err := writeAll(stdout, rendered); err != nil {
			_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", err)
			return 1
		}
		return 0
	}

	status, writeErr := safewrite.ReplaceFile(path, data, rendered)
	if status == safewrite.StatusUnchanged && errors.Is(writeErr, safewrite.ErrUnchanged) {
		_, _ = fmt.Fprintf(stderr, "cfx: unchanged %s\n", path)
		return 0
	}
	if status == safewrite.StatusReplaced {
		_, _ = fmt.Fprintf(stderr, "cfx: wrote %s\n", path)
		return 0
	}
	if status == safewrite.StatusReplacedDurabilityUncertain {
		_, _ = fmt.Fprintf(stderr, "cfx: replaced %s but durability is uncertain: %v\n", path, writeErr)
		return 1
	}
	if errors.Is(writeErr, safewrite.ErrPlatformUnsupported) {
		_, _ = fmt.Fprintf(stderr, "cfx: cannot write %s atomically on this platform: %v\n", path, writeErr)
		return 1
	}
	_, _ = fmt.Fprintf(stderr, "cfx: write %s failed, the file is unchanged: %v\n", path, writeErr)
	return 1
}

// printEditError writes err with exactly one "cfx: " prefix. Adapter and query
// errors already carry the prefix, while flag and positional errors do not.
func printEditError(stderr io.Writer, err error) {
	message := err.Error()
	if !strings.HasPrefix(message, "cfx: ") {
		message = "cfx: " + message
	}
	_, _ = fmt.Fprintln(stderr, message)
}

func parseEditArgs(args []string) (editOptions, []string, bool, error) {
	opts := editOptions{mode: config.ModeAuto, limits: query.DefaultLimits}
	seen := make(map[string]bool)
	var limitArgs, positionals []string
	parseOptions := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if parseOptions && arg == "--" {
			parseOptions = false
			continue
		}
		if parseOptions && (arg == "-h" || arg == "--help") {
			return opts, positionals, true, nil
		}
		if parseOptions && strings.HasPrefix(arg, "-") && arg != "-" {
			name, value, hasValue := strings.Cut(arg, "=")
			switch name {
			case "-m", "--mode", "-l", "--limit":
				key := "mode"
				if name == "-l" || name == "--limit" {
					key = "limit"
				}
				if key == "mode" && seen[key] {
					return opts, positionals, false, fmt.Errorf("duplicate --mode option")
				}
				seen[key] = true
				if !hasValue {
					i++
					if i >= len(args) {
						return opts, positionals, false, fmt.Errorf("%s requires a value", name)
					}
					value = args[i]
				}
				if key == "mode" {
					mode, err := config.ParseModeName(value)
					if err != nil {
						return opts, positionals, false, err
					}
					opts.mode = mode
				} else {
					limitArgs = append(limitArgs, value)
				}
			case "--write":
				if hasValue {
					return opts, positionals, false, fmt.Errorf("%s does not take a value", name)
				}
				if seen["write"] {
					return opts, positionals, false, fmt.Errorf("duplicate --write option")
				}
				seen["write"] = true
				opts.write = true
			default:
				return opts, positionals, false, fmt.Errorf("unknown option %q", name)
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	for _, item := range limitArgs {
		// Only the limits that apply to parse, edit, and render are accepted;
		// query-only limits would silently have no effect here.
		if !strings.HasPrefix(item, "input-bytes=") && !strings.HasPrefix(item, "output-bytes=") && !strings.HasPrefix(item, "string-bytes=") {
			return opts, positionals, false, fmt.Errorf("set and delete support input-bytes, output-bytes, and string-bytes limits")
		}
	}
	if len(limitArgs) > 0 {
		limits, err := query.ParseLimitOverrides(limitArgs)
		if err != nil {
			return opts, positionals, false, err
		}
		opts.limits = limits
	}
	return opts, positionals, false, nil
}

func checkEditPositionals(command string, positionals []string) error {
	required := 2
	if command == "set" {
		required = 3
	}
	if len(positionals) < required {
		names := "PATH and KEY"
		if command == "set" {
			names = "PATH, KEY, and VALUE"
		}
		return fmt.Errorf("%s requires %s", command, names)
	}
	if len(positionals) > required {
		return fmt.Errorf("too many positional arguments for %s", command)
	}
	return nil
}

func readEditInput(path string, stdin io.Reader, limit int64) ([]byte, error) {
	if config.IsStdinPath(path) {
		return readBounded(stdin, limit)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, readErr := readBounded(file, limit)
	closeErr := file.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return data, nil
}

// nonAssignmentTargetReason names the resolved node that cannot be edited in
// place. Array elements and inline-table members resolve to value nodes rather
// than declaration statements.
func nonAssignmentTargetReason(kind cfx.SyntaxNodeKind) string {
	switch kind {
	case cfx.SyntaxNodeArrayElement:
		return "the target is an array element, not an editable assignment"
	case cfx.SyntaxNodeInlineTable:
		return "the target is an inline table, not an editable assignment"
	default:
		return "the target is an inline container member, not an editable assignment"
	}
}

// applySet replaces an existing scalar or inserts a new assignment. A compound
// target is rejected before the edit so the diagnostic explains what the user
// asked for instead of surfacing only a generic library message.
func applySet(doc *cfx.SyntaxDocument, root cfx.Table, parts []string, value cfx.Value) error {
	if node, lookupErr := doc.LookupPath(parts); lookupErr == nil {
		switch node.Kind {
		case cfx.SyntaxNodeSection, cfx.SyntaxNodeArraySection:
			return fmt.Errorf("cannot set %q: the path is a table or section, not a scalar assignment", displayPath(parts))
		}
		if current, ok := node.Value(); ok {
			switch current.(type) {
			case cfx.TableValue:
				return fmt.Errorf("cannot set %q: the path is a table or section, not a scalar assignment", displayPath(parts))
			case cfx.Array:
				return fmt.Errorf("cannot set %q: the path holds an array; set replaces only scalar values", displayPath(parts))
			}
		}
		// Only a declaration statement can be edited in place. Members of
		// inline tables and arrays resolve to value nodes instead.
		if node.Kind != cfx.SyntaxNodeAssignment {
			return fmt.Errorf("cannot set %q: %s", displayPath(parts), nonAssignmentTargetReason(node.Kind))
		}
		if err := doc.ReplaceScalarPath(parts, value); err != nil {
			return fmt.Errorf("cannot replace %q: %v", displayPath(parts), err)
		}
		return nil
	}
	if len(parts) > 1 {
		// Dotted assignments create semantic tables without syntax nodes, so
		// parent existence is decided from the semantic tree.
		if !semanticPathExists(root, parts[:len(parts)-1]) {
			return fmt.Errorf("cannot insert %q: parent path %q does not exist", displayPath(parts), displayPath(parts[:len(parts)-1]))
		}
	}
	if err := doc.InsertAssignmentPath(parts, value); err != nil {
		return fmt.Errorf("cannot insert %q: %v", displayPath(parts), err)
	}
	return nil
}

// applyDelete removes one assignment. Sections are rejected explicitly because
// RemoveAssignmentPath would otherwise report only that an assignment is
// missing, which hides that the path names a section.
func applyDelete(doc *cfx.SyntaxDocument, parts []string) error {
	node, err := doc.LookupPath(parts)
	if err != nil {
		return fmt.Errorf("cannot delete %q: %v", displayPath(parts), err)
	}
	switch node.Kind {
	case cfx.SyntaxNodeSection, cfx.SyntaxNodeArraySection:
		return fmt.Errorf("cannot delete %q: it names a section; delete its assignments or array entries instead", displayPath(parts))
	}
	// Only a declaration statement can be removed. Members of inline tables
	// and arrays resolve to value nodes instead.
	if node.Kind != cfx.SyntaxNodeAssignment {
		return fmt.Errorf("cannot delete %q: %s", displayPath(parts), nonAssignmentTargetReason(node.Kind))
	}
	if err := doc.RemoveAssignmentPath(parts); err != nil {
		return fmt.Errorf("cannot delete %q: %v", displayPath(parts), err)
	}
	return nil
}

// verifyEdit renders the edited document, reparses it with the same options,
// and checks the intended change, the untouched remainder, and assertions.
func verifyEdit(command string, parts []string, want cfx.Value, before *cfx.Config, doc *cfx.SyntaxDocument, opts cfx.Options) ([]byte, error) {
	rendered, err := doc.Render()
	if err != nil {
		return nil, err
	}
	reparsed, err := cfx.ParseSyntaxBytes(rendered, opts)
	if err != nil {
		return nil, fmt.Errorf("edited document does not reparse: %v", err)
	}
	after := reparsed.Values()
	if command == "set" {
		var got cfx.Value
		ok := false
		if node, lookupErr := reparsed.LookupPath(parts); lookupErr == nil {
			got, ok = node.Value()
		}
		if !ok || !cfx.ValueEqual(got, want) {
			return nil, fmt.Errorf("edit verification failed: %q does not hold the new value", displayPath(parts))
		}
	} else if _, lookupErr := reparsed.LookupPath(parts); lookupErr == nil {
		return nil, fmt.Errorf("edit verification failed: %q still exists", displayPath(parts))
	}
	if !equalExceptPath(cfx.TableValue{T: before.Root}, cfx.TableValue{T: after.Root}, parts) {
		return nil, fmt.Errorf("edit verification failed: content outside %q changed", displayPath(parts))
	}
	if err := verifyAssertions(command, parts, before, after); err != nil {
		return nil, err
	}
	return rendered, nil
}

// equalExceptPath compares two semantic trees while allowing any difference at
// the edited path. It is the practical form of the untouched-content check: the
// edit may change only the selected assignment, not its siblings or parents.
func equalExceptPath(a, b cfx.Value, parts []string) bool {
	if len(parts) == 0 {
		return true
	}
	switch av := a.(type) {
	case cfx.TableValue:
		bv, ok := b.(cfx.TableValue)
		if !ok {
			return false
		}
		for key, aval := range av.T {
			bval, exists := bv.T[key]
			if key == parts[0] {
				if len(parts) == 1 {
					continue
				}
				if !exists {
					// A delete may remove the last member of a dotted-assignment
					// table, leaving no entry at all. Accept that only when the
					// removed subtree held nothing outside the edited path.
					if !removedWithinPath(aval, parts[1:]) {
						return false
					}
					continue
				}
				if !equalExceptPath(aval, bval, parts[1:]) {
					return false
				}
				continue
			}
			if !exists || !cfx.ValueEqual(aval, bval) {
				return false
			}
		}
		for key := range bv.T {
			if _, exists := av.T[key]; !exists && key != parts[0] {
				return false
			}
		}
		return true
	case cfx.Array:
		bv, ok := b.(cfx.Array)
		if !ok || len(av.V) != len(bv.V) {
			return false
		}
		index, indexed := indexPart(parts[0])
		if !indexed {
			return cfx.ValueEqual(a, b)
		}
		if index < 0 || index >= len(av.V) {
			return false
		}
		for i := range av.V {
			if i == index {
				if !equalExceptPath(av.V[i], bv.V[i], parts[1:]) {
					return false
				}
				continue
			}
			if !cfx.ValueEqual(av.V[i], bv.V[i]) {
				return false
			}
		}
		return true
	default:
		return cfx.ValueEqual(a, b)
	}
}

// removedWithinPath reports whether value holds nothing outside the edited
// path. After a delete, the edited path's first component can disappear from
// the tree entirely; this recursive check keeps the untouched-content
// guarantee by rejecting any nonempty sibling that the edit also removed.
func removedWithinPath(value cfx.Value, parts []string) bool {
	if len(parts) == 0 {
		return true
	}
	switch v := value.(type) {
	case cfx.TableValue:
		for key, child := range v.T {
			if key == parts[0] {
				if !removedWithinPath(child, parts[1:]) {
					return false
				}
				continue
			}
			if !isEmptyValue(child) {
				return false
			}
		}
		return true
	case cfx.Array:
		index, ok := indexPart(parts[0])
		if !ok || index < 0 || index >= len(v.V) {
			return false
		}
		for i, child := range v.V {
			if i == index {
				if !removedWithinPath(child, parts[1:]) {
					return false
				}
				continue
			}
			if !isEmptyValue(child) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// isEmptyValue reports whether a value carries no content, so removing it
// cannot lose data.
func isEmptyValue(value cfx.Value) bool {
	switch v := value.(type) {
	case cfx.TableValue:
		return len(v.T) == 0
	case cfx.Array:
		return len(v.V) == 0
	}
	return false
}

// verifyAssertions requires retained assertions to keep their exact meaning and
// removed assertions to disappear with their assignment. The library never
// rewrites an assertion, so any other outcome is rejected instead of silently
// accepted.
func verifyAssertions(command string, parts []string, before, after *cfx.Config) error {
	for path, assertion := range before.Assertions {
		got, ok := after.Assertions[path]
		if ok {
			if got != assertion {
				return fmt.Errorf("edit verification failed: assertion on %q changed from %q to %q", path, assertion, got)
			}
			if command == "delete" && assertionPathWithin(parts, path) {
				return fmt.Errorf("edit verification failed: assertion %q on %q remained after deleting the assignment", assertion, path)
			}
			continue
		}
		if command != "delete" || !assertionPathWithin(parts, path) {
			return fmt.Errorf("edit verification failed: assertion %q on %q was lost", assertion, path)
		}
	}
	for path := range after.Assertions {
		if _, ok := before.Assertions[path]; !ok {
			return fmt.Errorf("edit verification failed: the edit added an assertion on %q", path)
		}
	}
	return nil
}

// assertionPathWithin reports whether the canonical assertion path is the
// edited assignment or one of its descendants.
func assertionPathWithin(parts []string, path string) bool {
	decoded, err := cfx.ParseAssertionPath(path)
	if err != nil || len(decoded) < len(parts) {
		return false
	}
	for i, part := range parts {
		if index, ok := indexPart(part); ok {
			n, ok := decoded[i].(int)
			if !ok || n != index {
				return false
			}
			continue
		}
		key, ok := decoded[i].(string)
		if !ok || key != part {
			return false
		}
	}
	return true
}

// semanticPathExists reports whether the semantic tree resolves parts. It is
// used for insertion parents because dotted assignments create tables that
// have no corresponding syntax node.
func semanticPathExists(root cfx.Table, parts []string) bool {
	current := cfx.Value(cfx.TableValue{T: root})
	for _, part := range parts {
		switch container := current.(type) {
		case cfx.TableValue:
			value, ok := container.T[part]
			if !ok {
				return false
			}
			current = value
		case cfx.Array:
			index, ok := indexPart(part)
			if !ok || index < 0 || index >= len(container.V) {
				return false
			}
			current = container.V[index]
		default:
			return false
		}
	}
	return true
}

// normalizeEditParts converts bare decimal array indexes to the internal index
// component form. The library applies the same normalization inside every edit
// and lookup API, so verification must use the same components to compare the
// edited location rather than the whole array.
func normalizeEditParts(root cfx.Table, parts []string) []string {
	if len(parts) == 0 {
		return nil
	}
	current := cfx.Value(cfx.TableValue{T: root})
	result := make([]string, 0, len(parts))
	for _, raw := range parts {
		part := raw
		switch container := current.(type) {
		case cfx.TableValue:
			if _, isIndex := indexPart(part); isIndex {
				current = nil
			} else {
				current = container.T[part]
			}
		case cfx.Array:
			index, ok := arrayIndexPart(raw)
			if !ok || index < 0 || index >= len(container.V) {
				current = nil
			} else {
				part = makeEditIndexPart(index)
				current = container.V[index]
			}
		default:
			current = nil
		}
		result = append(result, part)
	}
	return result
}

// arrayIndexPart mirrors the library's array index normalization: an internal
// index component, a bracketed decimal index, or a bare decimal index.
func arrayIndexPart(part string) (int, bool) {
	if index, ok := indexPart(part); ok {
		return index, true
	}
	if len(part) >= 3 && part[0] == '[' && part[len(part)-1] == ']' {
		if index, ok := decimalIndex(part[1 : len(part)-1]); ok {
			return index, true
		}
	}
	return decimalIndex(part)
}

// decimalIndex parses a canonical bare decimal index. Leading zeros are
// rejected to match the library's normalization.
func decimalIndex(part string) (int, bool) {
	if part == "" || (len(part) > 1 && part[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(part); i++ {
		if part[i] < '0' || part[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(part)
	if err != nil {
		return 0, false
	}
	return n, true
}

// makeEditIndexPart encodes an array index in the decoded path form.
func makeEditIndexPart(index int) string {
	return "\x00" + strconv.Itoa(index)
}

// indexPart decodes the internal array-index component form. The decoded path
// form reserves a leading NUL byte for indexes.
func indexPart(part string) (int, bool) {
	if len(part) < 2 || part[0] != 0 {
		return 0, false
	}
	n := 0
	for i := 1; i < len(part); i++ {
		c := part[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// displayPath renders decoded components for diagnostics. Indexes are shown in
// bracket form; keys are shown verbatim because this text is not re-parsed.
func displayPath(parts []string) string {
	var b strings.Builder
	for i, part := range parts {
		if index, ok := indexPart(part); ok {
			fmt.Fprintf(&b, "[%d]", index)
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(part)
	}
	return b.String()
}
