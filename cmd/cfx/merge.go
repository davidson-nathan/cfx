package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/davidson-nathan/cfx/cmd/cfx/config"
	"github.com/davidson-nathan/cfx/cmd/cfx/query"
)

const mergeUsage = `Usage: cfx merge [--mode MODE] [--output FORMAT] [--conflict POLICY] [--limit NAME=VALUE] FILE...

Recursively merge configuration documents in argument order and write canonical
output to stdout. At least two input paths are required; one path may be - for
stdin, and stdin requires an explicit concrete mode.
  -m, --mode MODE       auto | conf | ini | cfx (default auto)
  -o, --output FORMAT   auto | conf | ini | cfx (default auto)
      --conflict POLICY last | error (default last)
      --limit NAME=VALUE input-bytes, visited-elements or output-bytes
  -h, --help            show this help

Auto input mode uses each filename extension independently. Automatic output
requires every input to resolve to the same mode. Under last, later assignments
replace earlier values; under error, unequal assignments at a semantic path
fail. Arrays and null values replace as a whole.
Exit statuses: 0 success, 1 processing failure, 2 usage error.
`

// autoOutputName reports whether name selects automatic output, using the same
// normalization as config.ParseOutputName: case-insensitive, trimmed, and an
// empty string means auto.
func autoOutputName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto":
		return true
	}
	return false
}

func runMerge(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(status int, err error) int {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\n", err)
		return status
	}
	mode := config.ModeAuto
	outputName, policyName := "auto", "last"
	var paths, limitArgs []string
	seen := map[string]bool{}
	parseOptions := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if parseOptions && arg == "--" {
			parseOptions = false
			continue
		}
		if parseOptions && (arg == "-h" || arg == "--help") {
			if i+1 != len(args) {
				return fail(2, fmt.Errorf("--help cannot be combined with other arguments"))
			}
			if err := writeAll(stdout, []byte(mergeUsage)); err != nil {
				return fail(1, fmt.Errorf("output error: %w", err))
			}
			return 0
		}
		if parseOptions && strings.HasPrefix(arg, "-") && arg != "-" {
			name, value, hasValue := strings.Cut(arg, "=")
			var key string
			switch name {
			case "-m", "--mode":
				key = "--mode"
			case "-o", "--output":
				key = "--output"
			case "--conflict":
				key = "--conflict"
			case "--limit":
				key = "--limit"
			default:
				return fail(2, fmt.Errorf("unknown option %q", name))
			}
			if key != "--limit" && seen[key] {
				return fail(2, fmt.Errorf("duplicate %s option", key))
			}
			seen[key] = true
			if !hasValue {
				i++
				if i >= len(args) {
					return fail(2, fmt.Errorf("%s requires a value", name))
				}
				value = args[i]
			}
			switch key {
			case "--mode":
				var err error
				mode, err = config.ParseModeName(value)
				if err != nil {
					return fail(2, err)
				}
			case "--output":
				outputName = value
			case "--conflict":
				policyName = value
			case "--limit":
				limitName, _, _ := strings.Cut(value, "=")
				switch limitName {
				case "input-bytes", "visited-elements", "output-bytes":
				default:
					return fail(2, fmt.Errorf("unsupported merge limit %q", limitName))
				}
				limitArgs = append(limitArgs, value)
			}
			continue
		}
		paths = append(paths, arg)
	}

	if len(paths) < 2 {
		return fail(2, fmt.Errorf("merge requires at least two input paths"))
	}
	for _, path := range paths {
		if path == "" {
			return fail(2, fmt.Errorf("merge input paths cannot be empty"))
		}
	}
	stdinCount := 0
	for _, path := range paths {
		if config.IsStdinPath(path) {
			stdinCount++
		}
	}
	if stdinCount > 1 {
		return fail(2, fmt.Errorf("only one merge input may be stdin"))
	}
	switch config.MergeConflictPolicy(policyName) {
	case config.MergeLast, config.MergeError:
	default:
		return fail(2, fmt.Errorf("unknown merge conflict policy %q", policyName))
	}

	overrides, err := query.ParseLimitOverrides(limitArgs)
	if err != nil {
		return fail(2, err)
	}
	limits := config.Limits{}
	for _, arg := range limitArgs {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "input-bytes":
			limits.MaxInputBytes = overrides.InputBytes
		case "visited-elements":
			limits.MaxTotalValues = overrides.VisitedElements
		case "output-bytes":
			limits.MaxOutputBytes = overrides.OutputBytes
		}
	}

	modes := make([]config.Mode, len(paths))
	for i, path := range paths {
		modes[i], err = config.ResolveInputMode(mode, path, false)
		if err != nil {
			return fail(1, fmt.Errorf("%s: %w", path, err))
		}
	}
	outputMode := modes[0]
	for _, inputMode := range modes[1:] {
		if inputMode != outputMode {
			if autoOutputName(outputName) {
				return fail(2, fmt.Errorf("--output auto requires all inputs to resolve to the same mode"))
			}
			break
		}
	}
	format, err := config.ParseOutputName(outputName, outputMode)
	if err != nil {
		return fail(2, err)
	}

	inputLimit := limits.MaxInputBytes
	if inputLimit == 0 {
		inputLimit = 64 * 1024 * 1024
	}
	inputs := make([]config.MergeInput, 0, len(paths))
	var totalBytes int64
	for i, path := range paths {
		remaining := inputLimit - totalBytes
		var data []byte
		if config.IsStdinPath(path) {
			data, err = readBounded(stdin, remaining)
		} else {
			var file *os.File
			file, err = os.Open(path)
			if err == nil {
				data, err = readBounded(file, remaining)
				closeErr := file.Close()
				if err == nil {
					err = closeErr
				}
			}
		}
		if err != nil {
			return fail(1, fmt.Errorf("%s: input error: %w", path, err))
		}
		if int64(len(data)) > inputLimit-totalBytes {
			return fail(1, fmt.Errorf("%s: input-bytes limit exceeded", path))
		}
		totalBytes += int64(len(data))
		doc, parseErr := config.ParseBytes(data, modes[i], config.Limits{MaxInputBytes: inputLimit})
		if parseErr != nil {
			return fail(1, fmt.Errorf("%s: %w", path, parseErr))
		}
		inputs = append(inputs, config.MergeInput{Path: path, Document: doc, Bytes: int64(len(data))})
	}

	encoded, err := config.Merge(inputs, config.MergeConflictPolicy(policyName), format, limits)
	if err != nil {
		return fail(1, err)
	}
	var output bytes.Buffer
	output.Write(encoded)
	if err := writeAll(stdout, output.Bytes()); err != nil {
		return fail(1, fmt.Errorf("output error: %w", err))
	}
	return 0
}
