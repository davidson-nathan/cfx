package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nathansandev/cfx/cfxq/config"
	formatter "github.com/nathansandev/cfx/cfxq/format"
	"github.com/nathansandev/cfx/cfxq/query"
	cfx "github.com/nathansandev/cfx/go"
)

const fmtUsage = `Usage: cfxq fmt [--mode MODE] [--check] [--limit NAME=VALUE] [PATH]

Format source on stdout without modifying files. PATH defaults to stdin,
which requires a concrete mode. Auto selects the mode by file extension.
  -m, --mode MODE  auto | conf | ini | cfx
      --check      exit 1 if formatting differs, 0 if unchanged
      --limit      input-bytes or output-bytes (repeatable)
  -h, --help       show this help

Exit 2 indicates a usage or processing failure.
`

func runFmt(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	mode, path := config.ModeAuto, "-"
	check, help, pathSet, options := false, false, false, true
	seen := map[string]bool{}
	var limits []string
	fail := func(err error) int {
		fmt.Fprintf(stderr, "cfxq: %v\n", err)
		return 2
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if options && arg == "--" {
			options = false
			continue
		}
		if options && strings.HasPrefix(arg, "-") && arg != "-" {
			name, value, hasValue := strings.Cut(arg, "=")
			key := name
			switch name {
			case "-m", "--mode":
				key = "--mode"
			case "-h", "--help":
				key = "--help"
			case "--check", "--limit":
			default:
				return fail(fmt.Errorf("unknown option %q", name))
			}
			if key != "--limit" && seen[key] {
				return fail(fmt.Errorf("duplicate %s option", key))
			}
			seen[key] = true
			if key == "--check" || key == "--help" {
				if hasValue {
					return fail(fmt.Errorf("%s does not take a value", name))
				}
				check = check || key == "--check"
				help = help || key == "--help"
				continue
			}
			if !hasValue {
				i++
				if i >= len(args) {
					return fail(fmt.Errorf("%s requires a value", name))
				}
				value = args[i]
			}
			if key == "--mode" {
				var err error
				mode, err = config.ParseModeName(value)
				if err != nil {
					return fail(err)
				}
			} else {
				if !strings.HasPrefix(value, "input-bytes=") && !strings.HasPrefix(value, "output-bytes=") {
					return fail(fmt.Errorf("fmt supports input-bytes and output-bytes limits"))
				}
				limits = append(limits, value)
			}
			continue
		}
		if pathSet || arg == "" {
			return fail(fmt.Errorf("fmt accepts at most one nonempty input path"))
		}
		path, pathSet = arg, true
	}
	l, err := query.ParseLimitOverrides(limits)
	if err != nil {
		return fail(err)
	}
	if help {
		if err := writeAll(stdout, []byte(fmtUsage)); err != nil {
			return fail(err)
		}
		return 0
	}
	mode, err = config.ResolveInputMode(mode, path, false)
	if err != nil {
		return fail(err)
	}
	var data []byte
	if config.IsStdinPath(path) {
		data, err = readBounded(stdin, l.InputBytes)
	} else {
		var file *os.File
		file, err = os.Open(path)
		if err == nil {
			data, err = readBounded(file, l.InputBytes)
			closeErr := file.Close()
			if err == nil {
				err = closeErr
			}
		}
	}
	if err != nil {
		return fail(fmt.Errorf("input error: %w", err))
	}
	cm, err := mode.ToCFX()
	if err != nil {
		return fail(err)
	}
	formatted, err := formatter.Format(data, cfx.Options{Mode: cm, MaxInputBytes: l.InputBytes, MaxOutputBytes: l.OutputBytes})
	if err != nil {
		return fail(err)
	}
	if check {
		if !bytes.Equal(data, formatted) {
			return 1
		}
		return 0
	}
	if err := writeAll(stdout, formatted); err != nil {
		return fail(fmt.Errorf("output error: %w", err))
	}
	return 0
}
