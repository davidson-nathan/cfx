package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nathansandev/cfx/cfxq/config"
	semanticdiff "github.com/nathansandev/cfx/cfxq/diff"
	"github.com/nathansandev/cfx/cfxq/query"
)

const diffUsage = `Usage: cfxq diff [--mode MODE] [--json] [--limit NAME=VALUE] LEFT RIGHT

Compare configuration values and assertions. Auto mode resolves each file
independently by extension. One operand may be - for stdin with an explicit mode.
  -m, --mode MODE  auto | conf | ini | cfx (default auto)
      --json       write a versioned report including values
      --limit      input-bytes, visited-elements, results or output-bytes
  -h, --help       show this help

Exit 0 means equal, 1 means differences, and 2 means failure.
`

func runDiff(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintf(stderr, "cfxq: %v\n", err); return 2 }
	mode := config.ModeAuto
	jsonOutput, help, options := false, false, true
	seen := map[string]bool{}
	var paths, limits []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if options && arg == "--" {
			options = false
			continue
		}
		if options && strings.HasPrefix(arg, "-") && arg != "-" {
			name, value, has := strings.Cut(arg, "=")
			key := name
			switch name {
			case "-m", "--mode":
				key = "--mode"
			case "-h", "--help":
				key = "--help"
			case "--json", "--limit":
			default:
				return fail(fmt.Errorf("unknown option %q", name))
			}
			if key != "--limit" && seen[key] {
				return fail(fmt.Errorf("duplicate %s option", key))
			}
			seen[key] = true
			if key == "--help" || key == "--json" {
				if has {
					return fail(fmt.Errorf("%s does not take a value", name))
				}
				help = help || key == "--help"
				jsonOutput = jsonOutput || key == "--json"
				continue
			}
			if !has {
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
				key, _, _ := strings.Cut(value, "=")
				switch key {
				case "input-bytes", "visited-elements", "results", "output-bytes":
				default:
					return fail(fmt.Errorf("unsupported diff limit %q", key))
				}
				limits = append(limits, value)
			}
			continue
		}
		paths = append(paths, arg)
	}
	l, err := query.ParseLimitOverrides(limits)
	if err != nil {
		return fail(err)
	}
	if help {
		if err := writeAll(stdout, []byte(diffUsage)); err != nil {
			return fail(err)
		}
		return 0
	}
	if len(paths) != 2 || paths[0] == "" || paths[1] == "" {
		return fail(fmt.Errorf("diff requires two input paths"))
	}
	if paths[0] == "-" && paths[1] == "-" {
		return fail(fmt.Errorf("only one diff operand may be stdin"))
	}
	modes := make([]config.Mode, 2)
	for i, path := range paths {
		modes[i], err = config.ResolveInputMode(mode, path, false)
		if err != nil {
			return fail(err)
		}
	}
	docs := make([]*config.Document, 2)
	for i, path := range paths {
		var data []byte
		if path == "-" {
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
			return fail(fmt.Errorf("%s: input error: %w", path, err))
		}
		docs[i], err = config.ParseBytes(data, modes[i], config.Limits{MaxInputBytes: l.InputBytes})
		if err != nil {
			return fail(fmt.Errorf("%s: %w", path, err))
		}
	}
	result, err := semanticdiff.Compare(docs[0], docs[1], semanticdiff.Limits{Visited: l.VisitedElements, Changes: l.Results})
	if err != nil {
		return fail(err)
	}
	var output bytes.Buffer
	if jsonOutput {
		output.WriteString(`{"version":1,"changes":[`)
		for i, change := range result.Changes {
			data, err := json.Marshal(change)
			if err != nil {
				return fail(err)
			}
			if int64(output.Len())+int64(len(data))+3 > l.OutputBytes {
				return fail(fmt.Errorf("diff output byte limit exceeded"))
			}
			if i > 0 {
				output.WriteByte(',')
			}
			output.Write(data)
		}
		output.WriteString("]}\n")
	} else {
		for _, change := range result.Changes {
			fmt.Fprintf(&output, "%s %s %s\n", change.Kind, change.Op, semanticdiff.HumanPath(change.Path))
			if int64(output.Len()) > l.OutputBytes {
				return fail(fmt.Errorf("diff output byte limit exceeded"))
			}
		}
	}
	if int64(output.Len()) > l.OutputBytes {
		return fail(fmt.Errorf("diff output byte limit exceeded"))
	}
	if err := writeAll(stdout, output.Bytes()); err != nil {
		return fail(fmt.Errorf("output error: %w", err))
	}
	if len(result.Changes) > 0 {
		return 1
	}
	return 0
}
