package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/davidson-nathan/cfx/cmd/cfx/config"
	"github.com/davidson-nathan/cfx/cmd/cfx/query"
	cfx "github.com/davidson-nathan/cfx/go"
)

const rootUsage = `Usage: cfx COMMAND [OPTIONS]

Commands:
  query, q   Query a configuration document
  fmt        Format source on stdout
  validate, v Validate a configuration document
  diff       Compare configuration documents
  merge      Merge configuration documents
  set        Set one assignment value in a configuration document
  delete     Delete one assignment from a configuration document

  --version  Print the embedded CFX version
  -h, --help Show this help

Use 'cfx COMMAND --help' for command options.
`

const usage = `Usage: cfx query [OPTIONS] [QUERY] [PATH]

Query a CONF, INI, or CFX document. PATH defaults to stdin and stdin requires
an explicit concrete mode. QUERY defaults to .

Options:
  -m, --mode MODE         auto | conf | ini | cfx (default auto)
  -o, --output FORMAT     auto | conf | ini | cfx (default auto)
  -n, --null-input        evaluate once with null instead of reading a document
  -f, --from-file FILE    read the query program from FILE
  -e, --exit-status       fail when the final result is false, null, or empty
      --limit NAME=VALUE  override one resource limit (repeatable)
  -h, --help              print this help

Use -- before positional arguments beginning with a dash.

Modes: .conf selects CONF, .ini selects INI, and .cfx selects CFX in auto mode.
Auto mode uses filename extensions only and is invalid for stdin. CONF and INI
values remain strings; CFX supports typed values. Configuration output is
canonical semantic output, not lossless source rendering.

Output is always canonical CONF, INI, or CFX. The default output format matches
the resolved input language. Every query result must be representable in the
selected format.
Exit statuses: 0 success, 1 processing failure or --exit-status false/null/empty
result, 2 usage error.

The query language is a closed language inspired by tools such as jq. It
supports paths, array iteration and indexes, literals, arrays and objects,
pipes, commas, comparisons, addition, fallback (a // b), conditionals
(if a then b else c end), immutable lexical bindings (expr as $name | body),
and the documented builtins, including startswith, endswith, and contains. It
does not support assignment, update operators, or arbitrary functions from
other query languages.
`

type options struct {
	mode       config.Mode
	output     string
	nullInput  bool
	exitStatus bool
	fromFile   string
	fromSet    bool
	query      string
	path       string
	limits     query.Limits
}

func main() {
	code := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	os.Exit(code)
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "-h")) {
		if err := writeAll(stdout, []byte(rootUsage)); err != nil {
			_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", err)
			return 1
		}
		return 0
	}
	if len(args) == 1 && args[0] == "--version" {
		if err := writeAll(stdout, []byte("cfx "+cfx.Version()+"\n")); err != nil {
			_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", err)
			return 1
		}
		return 0
	}
	switch args[0] {
	case "query", "q":
		return runQuery(args[1:], stdin, stdout, stderr)
	case "fmt":
		return runFmt(args[1:], stdin, stdout, stderr)
	case "validate", "v":
		return runValidate(args[1:], stdin, stdout, stderr)
	case "diff":
		return runDiff(args[1:], stdin, stdout, stderr)
	case "merge":
		return runMerge(args[1:], stdin, stdout, stderr)
	case "set":
		return runSet(args[1:], stdin, stdout, stderr)
	case "delete":
		return runDelete(args[1:], stdin, stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "cfx: unknown command %q\nTry 'cfx --help' for usage.\n", args[0])
		return 2
	}
}

func runQuery(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, help, err := parseArgs(args)
	if help && err == nil {
		if _, err := io.WriteString(stdout, usage); err != nil {
			_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", err)
			return 1
		}
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\nTry 'cfx query --help' for usage.\n", err)
		return 2
	}
	if err := validateOptions(opts); err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\nTry 'cfx query --help' for usage.\n", err)
		return 2
	}

	queryText, err := loadQuery(opts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\n", err)
		return 1
	}
	if !utf8.ValidString(queryText) {
		_, _ = fmt.Fprintln(stderr, "cfx: query file is not valid UTF-8")
		return 1
	}
	program, err := query.Parse(queryText, opts.limits)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}

	effectiveMode, err := config.ResolveInputMode(opts.mode, opts.path, opts.nullInput)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if err := program.CheckNestedPaths(effectiveMode.NestedPathAllowed()); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	format, err := config.ParseOutputName(opts.output, effectiveMode)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: %v\n", err)
		return 2
	}

	var input query.Value
	var assertions map[string]string
	if opts.nullInput {
		input = query.Null()
	} else {
		doc, loadErr := loadInputDocument(opts.path, stdin, effectiveMode, opts.limits)
		if loadErr != nil {
			_, _ = fmt.Fprintln(stderr, loadErr)
			return 1
		}
		input = doc.QueryRoot()
		if program.IsIdentity() && format == config.OutputCfx {
			assertions = doc.Assertions
		}
	}

	results, err := program.Evaluate(input)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	var output bytes.Buffer
	maxOutput := opts.limits.OutputBytes
	for i, result := range results {
		encoded, err := config.EncodeCanonical(result, format, assertions, configLimits(opts.limits), i)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		if len(encoded) == 0 || encoded[len(encoded)-1] != '\n' {
			encoded = append(encoded, '\n')
		}
		if int64(output.Len())+int64(len(encoded)) > maxOutput {
			_, _ = fmt.Fprintln(stderr, "cfx: output byte limit exceeded")
			return 1
		}
		output.Write(encoded)
	}
	if opts.exitStatus && (len(results) == 0 || !results[len(results)-1].Truthy()) {
		return 1
	}
	if err := writeAll(stdout, output.Bytes()); err != nil {
		_, _ = fmt.Fprintf(stderr, "cfx: output error: %v\n", err)
		return 1
	}
	return 0
}

func parseArgs(args []string) (options, bool, error) {
	opts := options{mode: config.ModeAuto, output: "auto", query: ".", path: "-", limits: query.DefaultLimits}
	seen := make(map[string]bool)
	limitArgs := []string{}
	positionals := []string{}
	parseOptions := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if parseOptions && arg == "--" {
			parseOptions = false
			continue
		}
		if parseOptions && (arg == "-h" || arg == "--help") {
			return opts, true, nil
		}
		if parseOptions && strings.HasPrefix(arg, "-") && arg != "-" {
			name, value, hasValue := strings.Cut(arg, "=")
			switch name {
			case "-m", "--mode", "-o", "--output", "-f", "--from-file":
				key := map[string]string{"-m": "mode", "--mode": "mode", "-o": "output", "--output": "output", "-f": "from-file", "--from-file": "from-file"}[name]
				if seen[key] {
					return opts, false, fmt.Errorf("duplicate --%s option", key)
				}
				seen[key] = true
				if !hasValue {
					i++
					if i >= len(args) {
						return opts, false, fmt.Errorf("%s requires a value", name)
					}
					value = args[i]
				}
				switch key {
				case "mode":
					var modeErr error
					opts.mode, modeErr = config.ParseModeName(value)
					if modeErr != nil {
						return opts, false, modeErr
					}
				case "output":
					opts.output = value
				case "from-file":
					if value == "" {
						return opts, false, fmt.Errorf("--from-file requires a file path")
					}
					opts.fromFile, opts.fromSet = value, true
				}
			case "-n", "--null-input", "-e", "--exit-status":
				key := map[string]string{"-n": "null-input", "--null-input": "null-input", "-e": "exit-status", "--exit-status": "exit-status"}[name]
				if hasValue {
					return opts, false, fmt.Errorf("%s does not take a value", name)
				}
				if seen[key] {
					return opts, false, fmt.Errorf("duplicate --%s option", key)
				}
				seen[key] = true
				switch key {
				case "null-input":
					opts.nullInput = true
				case "exit-status":
					opts.exitStatus = true
				}
			case "--limit":
				if !hasValue {
					i++
					if i >= len(args) {
						return opts, false, fmt.Errorf("--limit requires a value")
					}
					value = args[i]
				}
				limitArgs = append(limitArgs, value)
			default:
				return opts, false, fmt.Errorf("unknown option %q", name)
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	if opts.fromSet {
		if len(positionals) > 1 {
			return opts, false, fmt.Errorf("--from-file accepts at most one input path")
		}
		if len(positionals) == 1 {
			opts.path = positionals[0]
		}
	} else {
		if len(positionals) > 2 {
			return opts, false, fmt.Errorf("too many positional arguments")
		}
		if len(positionals) > 0 {
			opts.query = positionals[0]
		}
		if len(positionals) > 1 {
			opts.path = positionals[1]
		}
	}
	if len(limitArgs) > 0 {
		var err error
		opts.limits, err = query.ParseLimitOverrides(limitArgs)
		if err != nil {
			return opts, false, err
		}
	}
	return opts, false, nil
}

func validateOptions(opts options) error {
	if _, err := config.ParseOutputName(opts.output, opts.mode); err != nil && opts.output != "auto" {
		return err
	}
	if opts.output != "auto" {
		if _, err := config.ParseOutputName(opts.output, config.ModeCfx); err != nil {
			return err
		}
	}
	return nil
}

func loadQuery(opts options) (string, error) {
	if !opts.fromSet {
		return opts.query, nil
	}
	file, err := os.Open(opts.fromFile)
	if err != nil {
		return "", fmt.Errorf("query file: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := readBounded(file, opts.limits.QueryBytes)
	if err != nil {
		return "", fmt.Errorf("query file: %w", err)
	}
	return string(data), nil
}

var errInputLimit = errors.New("input byte limit exceeded")

// loadInputDocument reads one document from stdin or a file and parses it in
// mode. Reads stay bounded by limits.InputBytes for both sources, a file close
// error is reported only when the read succeeded, and the parse error keeps its
// own diagnostic without the input-error prefix.
func loadInputDocument(path string, stdin io.Reader, mode config.Mode, limits query.Limits) (*config.Document, error) {
	var data []byte
	var err error
	if config.IsStdinPath(path) {
		data, err = readBounded(stdin, limits.InputBytes)
	} else {
		var file *os.File
		file, err = os.Open(path)
		if err == nil {
			data, err = readBounded(file, limits.InputBytes)
			closeErr := file.Close()
			if err == nil {
				err = closeErr
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("cfx: input error: %w", err)
	}
	return config.ParseBytes(data, mode, configLimits(limits))
}

// readBounded reads at most limit bytes and fails when the source has more. It
// requests limit+1 bytes so an oversized source is detected without trusting
// any size hint the reader may report.
func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errInputLimit
	}
	return data, nil
}

func configLimits(limits query.Limits) config.Limits {
	return config.Limits{MaxInputBytes: limits.InputBytes, MaxOutputBytes: limits.OutputBytes}
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
