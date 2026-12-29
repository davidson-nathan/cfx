package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/davidson-nathan/cfx/cmd/cfx/config"
	"github.com/davidson-nathan/cfx/cmd/cfx/query"
	cfx "github.com/davidson-nathan/cfx/go"
)

const validateUsage = `Usage: cfx validate [--mode MODE] [--json] [--limit input-bytes=VALUE] [PATH]

Validate a CONF, INI, or CFX document without modifying it.
PATH defaults to stdin; stdin requires a concrete mode. Auto selects by
filename extension only.

  -m, --mode MODE  auto | conf | ini | cfx (default auto)
      --json       write a structured result to stdout
      --limit      override the input-bytes limit
  -h, --help       show this help

Exit statuses are 0 for valid, 1 for processing failure, and 2 for usage errors.
`

type validationOptions struct {
	mode  config.Mode
	path  string
	json  bool
	limit int64
	help  bool
}

type validationPosition struct {
	Offset int `json:"offset"`
	Line   int `json:"line"`
	Column int `json:"column"`
}

type validationDiagnostic struct {
	Category string               `json:"category"`
	Message  string               `json:"message"`
	Position *validationPosition  `json:"position,omitempty"`
	Related  []validationPosition `json:"related,omitempty"`
}

type validationResult struct {
	Valid       bool                   `json:"valid"`
	Path        string                 `json:"path"`
	Mode        string                 `json:"mode,omitempty"`
	Diagnostics []validationDiagnostic `json:"diagnostics"`
}

// Bound messages independently of input size so structured diagnostics remain
// useful to clients with bounded output buffers. Count Unicode code points.
const maxValidationMessageRunes = 4096

func boundValidationMessage(message string) string {
	count, cut := 0, 0
	for i := range message {
		if count == maxValidationMessageRunes-1 {
			cut = i
		}
		if count == maxValidationMessageRunes {
			return message[:cut] + "…"
		}
		count++
	}
	return message
}

func parseValidateArgs(args []string) (validationOptions, error) {
	opts := validationOptions{mode: config.ModeAuto, path: "-", limit: query.DefaultLimits.InputBytes}
	seen := map[string]bool{}
	pathSet, parseOptions := false, true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if parseOptions && arg == "--" {
			parseOptions = false
			continue
		}
		if parseOptions && strings.HasPrefix(arg, "-") && arg != "-" {
			name, value, hasValue := strings.Cut(arg, "=")
			key := name
			switch name {
			case "-m", "--mode":
				key = "--mode"
			case "-h", "--help":
				key = "--help"
			case "--json", "--limit":
			default:
				return opts, fmt.Errorf("unknown option %q", name)
			}
			if seen[key] {
				return opts, fmt.Errorf("duplicate %s option", key)
			}
			seen[key] = true
			if key == "--help" || key == "--json" {
				if hasValue {
					return opts, fmt.Errorf("%s does not take a value", name)
				}
				if key == "--help" {
					opts.help = true
				} else {
					opts.json = true
				}
				continue
			}
			if !hasValue {
				i++
				if i >= len(args) {
					return opts, fmt.Errorf("%s requires a value", name)
				}
				value = args[i]
			}
			if key == "--mode" {
				mode, err := config.ParseModeName(value)
				if err != nil {
					return opts, err
				}
				opts.mode = mode
			} else {
				if !strings.HasPrefix(value, "input-bytes=") {
					return opts, fmt.Errorf("validate only supports the input-bytes limit")
				}
				limits, err := query.ParseLimitOverrides([]string{value})
				if err != nil {
					return opts, err
				}
				opts.limit = limits.InputBytes
			}
			continue
		}
		if pathSet || arg == "" {
			return opts, fmt.Errorf("validate accepts at most one nonempty input path")
		}
		opts.path, pathSet = arg, true
	}
	return opts, nil
}

func validationError(err error, fallback string) validationDiagnostic {
	d := validationDiagnostic{Category: fallback, Message: err.Error()}
	if e, ok := config.AsError(err); ok {
		d.Message = e.Message
		if e.Cause != nil && !strings.Contains(d.Message, e.Cause.Error()) {
			d.Message += ": " + e.Cause.Error()
		}
		if e.Category != "" {
			d.Category = string(e.Category)
		} else if e.Kind != "" {
			d.Category = string(e.Kind)
		}
		d.Position = validationPos(e.Position)
		if e.FirstPosition != nil {
			d.Related = append(d.Related, *validationPos(e.FirstPosition))
		}
	}
	d.Message = boundValidationMessage(d.Message)
	return d
}

func validationPos(p *cfx.Position) *validationPosition {
	if p == nil {
		return nil
	}
	return &validationPosition{Offset: p.Offset, Line: p.Line, Column: p.Column}
}

func runValidate(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, err := parseValidateArgs(args)
	if err == nil && !opts.help && opts.mode == config.ModeAuto && config.IsStdinPath(opts.path) {
		err = fmt.Errorf("mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx")
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\nTry 'cfx validate --help' for usage.\n", err)
		return 2
	}
	if opts.help {
		if err := writeAll(stdout, []byte(validateUsage)); err != nil {
			_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", err)
			return 1
		}
		return 0
	}

	result := validationResult{Path: opts.path, Diagnostics: []validationDiagnostic{}}
	mode, err := config.ResolveInputMode(opts.mode, opts.path, false)
	if err != nil {
		result.Diagnostics = append(result.Diagnostics, validationError(err, "invalid-mode"))
	} else {
		result.Mode = mode.String()
		var data []byte
		if config.IsStdinPath(opts.path) {
			data, err = readBounded(stdin, opts.limit)
		} else {
			var file *os.File
			file, err = os.Open(opts.path)
			if err == nil {
				data, err = readBounded(file, opts.limit)
				closeErr := file.Close()
				if err == nil {
					err = closeErr
				}
			}
		}
		if err != nil {
			category := "io-failure"
			if errors.Is(err, errInputLimit) {
				category = "resource-limit"
			}
			result.Diagnostics = append(result.Diagnostics, validationError(err, category))
		} else if _, err = config.ParseBytes(data, mode, config.Limits{MaxInputBytes: opts.limit}); err != nil {
			result.Diagnostics = append(result.Diagnostics, validationError(err, "parse"))
		}
	}
	result.Valid = len(result.Diagnostics) == 0
	if opts.json {
		data, marshalErr := json.Marshal(result)
		if marshalErr == nil {
			marshalErr = writeAll(stdout, append(data, '\n'))
		}
		if marshalErr != nil {
			_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", marshalErr)
			return 1
		}
	} else {
		for _, d := range result.Diagnostics {
			_, _ = fmt.Fprintf(stderr, "%s:", result.Path)
			if d.Position != nil {
				_, _ = fmt.Fprintf(stderr, "%d:%d:", d.Position.Line, d.Position.Column)
			}
			_, _ = fmt.Fprintf(stderr, " %s: %s\n", d.Category, d.Message)
			for _, p := range d.Related {
				_, _ = fmt.Fprintf(stderr, "%s:%d:%d: previous declaration\n", result.Path, p.Line, p.Column)
			}
		}
	}
	if !result.Valid {
		return 1
	}
	return 0
}
