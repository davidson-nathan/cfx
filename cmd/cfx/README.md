# cfx

`cfx` queries CONF, INI, and CFX files. Its query language selects and transforms
configuration values. CONF and INI assignments contain strings.
CFX assignments can also contain numbers, Booleans, nulls, arrays, and tables.

## Contents

- [Install](#install)
- [Quickstart](#quickstart)
- [Invocation](#invocation)
- [Validation](#validation)
- [Set and delete](#set-and-delete)
- [Resource limits](#resource-limits)
- [Query language](#query-language)
- [Examples](#examples)
- [Formatting](#formatting)
- [Semantic diff](#semantic-diff)
- [Merge](#merge)

## Install

Install the current release with the platform installer described in the
[project README](../../README.md#install). Release bundles include `cfx`, the C
and C++ libraries, public headers, and CMake package files.

## Quickstart

In POSIX shells, enclose the query in single quotes to pass it as one argument.
The following command reads a CFX config from standard input and selects its `port` value.

```sh
printf '%s\n' 'port = 8080' | cfx query --mode cfx '{port: .port}'
# stdout:
# port = 8080
```

The expression `{port: .port}` puts the value of `.port` under the output key
`port`. Queries must return objects or tables for configuration output. Use
`.` to return the entire input document.

The aliases `q` and `v` select query and validate respectively. Use
`cfx query -- QUERY PATH` for arguments beginning with a dash. Print the
version with `cfx --version`.

`cfx set` and `cfx delete` edit one assignment and print or write the result;
see [Set and delete](#set-and-delete).

## Invocation

```text
cfx query [OPTIONS] [QUERY] [PATH]
```

The default query is `.`. Omit the path or pass `-` to read from standard input.

| Option | Behavior |
| --- | --- |
| `-m`, `--mode MODE` | Choose `conf`, `ini`, or `cfx` explicitly. The default, `auto`, matches those filename extensions regardless of case and rejects unknown extensions. Standard input requires an explicit format. |
| `-o`, `--output FORMAT` | Write `conf`, `ini`, or `cfx`. The default, `auto`, uses the input format. |
| `-n`, `--null-input` | Evaluate once with `null` as input. Specify an explicit input format. |
| `-f`, `--from-file FILE` | Read the UTF-8 query from a file, subject to the `query-bytes` limit. The only positional argument is the optional input path. |
| `-e`, `--exit-status` | Return status 1 when the query produces no results or its final result is false or null. |
| `cfx --version` | Print the CFX version embedded when `cfx` was built. |
| `-h`, `--help` | Show command-line help. |

## Validation

Use `cfx validate [--mode MODE] [--json] [--limit input-bytes=VALUE] [PATH]`
to check a document without changing it. The default mode is `auto`, which
uses the filename extension. Omit PATH or pass `-` for stdin, with an explicit
mode of `conf`, `ini`, or `cfx`. Use `--` before a path beginning with `-`.
Validation does not expand values or discover additional files.

```sh
# CI fails with status 1 if the file is invalid or cannot be read.
cfx validate app.cfx

# Validate a stream.
printf '%s\n' 'port = 8080' | cfx validate --mode cfx

# Editors can read one JSON object from stdout, including on processing failure.
cfx validate --json app.cfx
```

By default, success is silent and diagnostics go to stderr. Exit status 0 means
valid, 1 means processing failed, and 2 means the command was used incorrectly.
The `input-bytes` limit has the same default and maximum as the query command.
The JSON result has `valid` (Boolean), `path` (string, `-` for stdin),
optional `mode` (resolved language), and `diagnostics` (an array). Each
diagnostic has a stable `category`, a human-readable `message`, an optional
`position`, and an optional `related` array of earlier declaration positions.
Positions contain a zero-based byte `offset` and one-based `line` and
Unicode-scalar `column`. Success has an empty diagnostics array. Usage errors
are reported on stderr before validation starts.

For example, a valid stdin document produces

```json
{"valid":true,"path":"-","mode":"cfx","diagnostics":[]}
```

Use `cfx query -- validate` to pass a query named validate.

## Set and delete

`cfx set` and `cfx delete` edit one assignment in a CONF, INI, or CFX document.

```text
cfx set [--mode MODE] [--write] [-l|--limit NAME=VALUE ...] PATH KEY VALUE
cfx delete [--mode MODE] [--write] [-l|--limit NAME=VALUE ...] PATH KEY
```

PATH is a file path, or `-` for standard input. Standard input requires a
concrete `conf`, `ini`, or `cfx` mode. Use `--` before positional arguments
beginning with a dash.

| Option | Behavior |
| --- | --- |
| `-m`, `--mode MODE` | Choose `conf`, `ini`, or `cfx`. The default, `auto`, selects by filename extension. |
| `--write` | Atomically replace PATH with the result instead of printing it. Requires a file path. |
| `-l`, `--limit NAME=VALUE` | Override `input-bytes`, `output-bytes`, or `string-bytes`. Other limit names are rejected. |

Without `--write`, the edited document is written to standard output and PATH
is not modified. With `--write`, standard output stays empty and a status
message goes to standard error.

KEY is a key path with `.` separators and `[N]` array indexes, such as
`items[1].name`. Components can be quoted, as in `a."b.c".d`, and `\.`, `\\`,
and `\[` escape a separator or bracket. Inside a quoted component, `\"` and
`\\` escape a quote or backslash. A bare decimal index such as `items.1.name`
is also accepted.

VALUE is one CFX literal in CFX mode, such as `3`, `"text"`, or `[1, 2]`. In
CONF and INI mode it is a plain string, so quotes and escapes stay literal.

`set` replaces an existing scalar assignment or inserts an assignment under an
existing parent. It rejects a missing parent, a target that is a table,
section, or array, and a member of an inline table or array, which is not an
editable assignment. `delete` removes one assignment; it rejects a missing
target, a section, and an inline container member.

The edited document is rendered and reparsed before output. The result is
checked for the intended change, unchanged content elsewhere, and assertions.
An assertion on a retained assignment is preserved, an edit that violates or
loses an assertion is rejected, and deleting an assignment also removes its
assertion.

| Exit status | Meaning |
| --- | --- |
| `0` | Success, including an unchanged file |
| `1` | Processing, verification, or I/O failure |
| `2` | Command-line usage error |

### Writing files

On Linux, `--write` stages the replacement in the target directory, verifies
its identity, contents, and metadata, and atomically renames it over PATH. It
refuses symbolic links, non-regular files, hard-linked files, and files with
extended attributes or ACLs. Ownership, permissions, and times are preserved,
and a target whose metadata cannot be preserved is refused before the target
changes. Unchanged content is not rewritten. A failure after the rename is
reported as replaced with uncertain durability and exits 1.

On Windows and other non-Linux platforms, `--write` is refused.

A narrow window remains between the final check and the rename, so a
concurrent change in that window is not detected. The replacement is a new
inode, so processes holding the old file open keep the old contents. Sparse
files are not preserved.

```sh
# CFX mode: replace a scalar and print the document.
printf '%s\n' 'port = 8080' | cfx set --mode cfx - port 9090
# stdout:
# port = 9090

# Quoted key component with an array index.
printf '%s\n' '[[items]]' 'name = "a"' '---' 'name = "b"' |
  cfx set --mode cfx - items[1].name '"c"'
# stdout:
# [[items]]
# name = "a"
# ---
# name = "c"

# Replace the file atomically.
cfx set --mode cfx --write app.cfx port 9090
# stderr:
# cfx: wrote app.cfx

# Delete an assignment and its assertion.
printf '%s\n' 'a: int = 1' 'b = 2' | cfx delete --mode cfx - a
# stdout:
# b = 2

# CONF values are plain strings.
printf '%s\n' 'key = old' | cfx set --mode conf - key new
# stdout:
# key = new

# Standard input requires a concrete mode; this exits 2.
printf '%s\n' 'a = 1' | cfx set - a 2

# --write needs a file path; this exits 2.
printf '%s\n' 'a = 1' | cfx set --write - a 2
```

## Resource limits

Use `--limit NAME=VALUE` to set a resource limit. Supply a positive decimal
count up to the maximum shown below. To set several limits, repeat the option
with a different name each time.

| Limit | Default | Maximum |
| --- | ---: | ---: |
| `input-bytes` | 16,777,216 | 67,108,864 |
| `query-bytes` | 1,048,576 | 4,194,304 |
| `ast-nodes` | 100,000 | 400,000 |
| `call-depth` | 128 | 256 |
| `path-steps` | 256 | 1,024 |
| `results` | 100,000 | 400,000 |
| `visited-elements` | 1,000,000 | 4,000,000 |
| `string-bytes` | 16,777,216 | 67,108,864 |
| `output-bytes` | 67,108,864 | 268,435,456 |

## Query language

The query language supports identity (`.`), lookup by key or index, array
iteration, string, number, Boolean, and null literals, array and object
constructors, pipes, comma-separated results, comparisons, addition, fallback
(`a // b`), conditionals (`if a then b else c end`), and immutable lexical
bindings (`expr as $name | body`). Its built-in functions include `keys`,
`length`, `type`, `tostring`, `tonumber`, `sort`, `unique`, `reverse`, `add`,
`empty`, `map`, `select`, `has`, and `sort_by`, plus the string predicates
`startswith`, `endswith`, and `contains`.

Path forms include `.`, `.name`, `.name.child`, `.["quoted key"]`,
`.items[index]`, and `.items[]`. Object constructors use
`{name, value: expression}`. Arrays use `[expression, expression]`.
Parentheses group expressions. A bound variable is a standalone expression
written `$name`; path steps stay rooted at `.`, so member access on a binding
is written `$name | .key`. Functions with arguments use forms such as
`select(expression)`, `map(expression)`, `has(expression)`, and
`sort_by(expression)`. Zero-argument built-ins are written without
parentheses.

The language is closed: it does not provide assignment or update operators,
`and`, `or`, `not`, `elif`, `?`, `reduce`, `foreach`, regular expressions,
arbitrary functions, filesystem access, or environment access. `contains` is
string substring containment only, not array or object membership.

### Precedence

Operators bind from loosest to tightest as `,`, `|`, `//`, comparisons, `+`,
then primaries. A `//` chain evaluates left to right as one node, and a
comparison takes at most one operator. `as` is not a precedence level: in
`a | b as $x | c` the binding applies to `b`, and its body extends to the
right. So `1 | null // 2` is `1 | (null // 2)`, `1 + 2 // 3` is
`(1 + 2) // 3`, and `a as $x | b | c` binds `a` and runs `b | c` as the body.
Keywords are recognized only in expression position, so `if`, `then`, `else`,
`end`, and `as` remain usable as object keys and path names, as in `{if: 1}`,
`{as}`, and `.end`.

### Fallback, conditionals, and bindings

`left // right` evaluates `left` completely and keeps only truthy values;
only `false` and `null` are falsy. If any value is kept, it returns them in
order without evaluating `right`; otherwise it evaluates `right` on the same
input and returns all of its values. A chain `a // b // c` is one
left-to-right node whose first operand yielding a truthy value ends it, and an
empty left generator behaves like an all-falsy left side.

`if condition then yes else no end` evaluates the condition completely, then
for each condition value, in order, evaluates exactly one branch against the
original input: `yes` when the value is truthy, `no` otherwise. Results are
concatenated in condition order, and an empty condition produces no results.
`else` is required; nest `if` for more cases.

`expr as $name | body` evaluates `expr` completely, then for each value binds
`$name` to it and evaluates `body` against the original input, concatenating
the body results. An empty `expr` skips the body. Bindings are immutable and
lexically scoped: `$name` is visible only inside `body`, including nested
pipes, branches, and call arguments, and not inside `expr`, in a sibling
comma element, or after the binding. A nested binding of the same name
shadows the outer one, and bindings associate to the right:
`a as $x | b as $y | c` is `a as $x | (b as $y | c)`.

For example:

| Query | Input | Result |
| --- | --- | --- |
| `null // 1` | `null` | `1` |
| `0 // 1` | `null` | `0` |
| `.items[] // 9` | `{items: [null, 3]}` | `3` |
| `.items[] \| . // 9` | `{items: [null, 3]}` | `9`, `3` |
| `if 0 then 1 else 2 end` | `null` | `1` |
| `if empty then 1 else 2 end` | `null` | no results |
| `if true, false then 1 else 2 end` | `null` | `1`, `2` |
| `1 as $x \| $x` | `null` | `1` |
| `1 as $x \| (2 as $x \| $x)` | `null` | `2` |
| `.items[] as $x \| $x + 1` | `{items: [1, 2]}` | `2`, `3` |
| `empty as $x \| 1` | `null` | no results |
| `{n: 5} as $x \| .n + ($x \| .n)` | `{n: 5}` | `10` |

### String predicates

`startswith(expr)`, `endswith(expr)`, and `contains(expr)` require a string
input and exactly one argument that produces exactly one string. They return
one Boolean using prefix, suffix, or substring matching; empty prefixes,
suffixes, and needles return true. `contains` is substring containment only,
not array or object membership. A non-string input reports
`startswith requires a string input` (or the matching name), and an argument
that does not produce exactly one string reports
`startswith argument must produce exactly one string`. Zero arguments or more
than one are parse errors: `startswith requires exactly one argument`.

### Built-in behavior

| Built-in | Behavior |
| --- | --- |
| `keys` | Returns sorted object keys or integer array indexes. |
| `length` | Counts Unicode scalars in a string, or elements or members in an array or object. |
| `type` | Returns `null`, `boolean`, `number`, `string`, `array`, or `object` as a string. |
| `tostring` | Converts a value to text. Arrays and objects use compact JSON-style text. |
| `tonumber` | Parses a numeric string as a signed 64-bit integer or finite binary64 float. |
| `sort`, `unique` | Sort an array, or sort and remove equal values. |
| `reverse` | Reverses an array or the Unicode scalars of a string. |
| `add` | Combines array elements of the same kind. Empty arrays produce null. |
| `empty` | Produces no results. |
| `map(expr)` | Evaluates `expr` on each array element and collects its results. |
| `select(expr)` | Emits the input for each truthy result of `expr`. Only false and null are falsy. |
| `has(expr)` | Checks an object for a string key or an array for a nonnegative integer index. |
| `sort_by(expr)` | Stably sorts an array by the single value produced for each element. |
| `startswith(expr)` | Reports whether the string input begins with the single string produced by `expr`. |
| `endswith(expr)` | Reports whether the string input ends with the single string produced by `expr`. |
| `contains(expr)` | Reports whether the string input contains the single string produced by `expr`. |

Numbers, strings, arrays, and objects support addition with values of the same
kind. Object addition keeps the right-hand value for duplicate keys. Numeric
overflow and inexact integer-to-float conversion in mixed addition fail.
Comparison orders kinds as null, Boolean, number, string, array, then object.

For example, this query filters an array of tables and returns one table.

```sh
printf '%s\n' 'items = [{name = "a", active = true}, {name = "b", active = false}]' |
  cfx query --mode cfx '{names: ([.items[] | select(.active) | .name])}'
# stdout:
# names = ["a"]
```

Resource counters include intermediate results and strings. Array iteration,
`keys`, `sort`, `unique`, `reverse`, `map`, `sort_by`, and `add` charge visited
elements where they traverse collections. Combining nested arrays
or objects with `add` also charges their members. A limit violation reports an
error and produces no configuration output.

Fallback, conditionals, and bindings add no limit names. A `//` chain is one
AST node however long it is, nested bindings and conditionals consume
`call-depth`, and variable references and the branch or binding bodies that
run charge results and string bytes like any other expression.

Query diagnostics report a zero-based byte offset and one-based line and
Unicode-scalar column. For example, `"é" @` reports byte 5, column 5. A
`$name` with no enclosing binding is a parse error, even in a branch that
would not run: `. | $missing` reports
`cfx: parse at byte 4 (line 1, column 5): unbound variable "$missing"`. A `$`
not followed by an identifier reports `expected variable name`, and
`$name.foo` reports `trailing input`; write `$name | .foo` instead.

## Output and exit status

`cfx` writes canonical CONF, INI, or CFX. It omits comments and uses standard
whitespace, ordering, quoting, and number formatting. It leaves input files
untouched, except that `set` and `delete` with `--write` replace the target
file.

A direct identity query (`.`, including parentheses) retains CFX type
assertions when writing CFX. Constructed or transformed results do not carry
assertions, and fallback, conditionals, and bindings are not identity
expressions. Conversion to CONF or INI also omits CFX assertions. Comments and
source formatting are omitted for every query.

Each result is encoded separately as a configuration document. For CONF or INI
output, shape the result as string assignments with at most one level of
sections. Use `tostring` to convert a typed scalar to a string when needed.

| Exit status | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Input, query, evaluation, conversion, or output failure, or an unmet `--exit-status` condition |
| `2` | Command-line usage error |

For `set` and `delete`, exit status 1 also covers verification and write
failures; see [Set and delete](#set-and-delete).

When the parser provides a source location, `cfx` reports it as
`cfx: line:column: message` for standard input. Lines and Unicode scalar
columns start at one.

Diagnostics go to standard error. `cfx` evaluates the query and encodes every
result before writing to standard output.

## Examples

The following examples show queries and their output.

```sh
printf '%s\n' 'enabled = true' | cfx query --mode cfx '{enabled: .enabled}'
# stdout:
# enabled = true
```

```sh
printf '%s\n' 'host = localhost' | cfx query --mode ini '.'
# stdout:
# host = localhost
```

```sh
printf '%s\n' 'host = localhost' | cfx query --mode conf --output ini '.'
# stdout:
# host = localhost
```

```sh
printf '%s\n' 'message = "ready"' | cfx query --mode cfx '{message: .message}'
# stdout:
# message = "ready"
```

This example reads a file and selects the input format from its extension.

```sh
tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT
printf '%s\n' 'port = 8080' >"$tmpdir/app.cfx"
cfx query --mode auto '{port: .port}' "$tmpdir/app.cfx"
# stdout:
# port = 8080
```

## Build and test

Run these commands from the repository root. They use the root Go module and
the CFX Go library in the same checkout.

```sh
mkdir -p build
sh tools/generate-version.sh go
CGO_ENABLED=0 go build -buildvcs=false -tags cfx_version_generated \
  -o build/cfx ./cmd/cfx
build/cfx --version
go test ./cmd/cfx/...
```

`cfx` builds with the copy of the CFX Go library in `go/`. Release builds use
the same tag for the Go library and the C and C++ libraries.

### Benchmarks and profiles

Run the query benchmarks with five samples:

```sh
go test ./cmd/cfx/query -run '^$' -bench '^(BenchmarkParseLongPipe|BenchmarkParseLongAdd|BenchmarkEvalLongPipe|BenchmarkEvalLongAdd|BenchmarkEvalNestedPaths|BenchmarkEvalIteration|BenchmarkEvalMapSelect|BenchmarkEvalSortObject|BenchmarkCompareNumbers|BenchmarkStringOperations)$' -benchmem -count 5
```

`-run '^$'` skips the unit tests, `-benchmem` reports memory and allocations per
operation, and `-count 5` takes five samples. Compare medians across runs made
on the same machine, Go version, and build settings.

Capture CPU and allocation profiles for both benchmark suites:

```sh
mkdir -p /tmp/opencode
go test ./cmd/cfx/query -run '^$' -bench '^Benchmark' -benchmem -cpuprofile /tmp/opencode/query.cpu -memprofile /tmp/opencode/query.mem -count 1
go test ./cmd/cfx/config -run '^$' -bench '^Benchmark' -benchmem -cpuprofile /tmp/opencode/config.cpu -memprofile /tmp/opencode/config.mem -count 1
```

Profiles are written under `/tmp/opencode/`, so create that directory first if
it does not exist. Profiling requires `-count 1`. Inspect a captured profile
with:

```sh
go tool pprof -top /tmp/opencode/query.cpu
go tool pprof -top /tmp/opencode/config.cpu
```

The benchmark commands run through `go test` and need no generated version
source or build tag.

## Source layout

`main.go` handles command-line options. `query/` implements the query parser,
evaluator, and value model. `config/` adapts the CFX Go library for document
parsing, mode selection, value conversion, and canonical output encoding.

## Formatting

`cfx fmt [--mode MODE] [--check] [--limit NAME=VALUE] [PATH]` writes
formatted UTF-8 source to stdout. It never modifies files. Omit PATH or use
`-` with an explicit mode for stdin. Auto mode selects by extension.

```sh
cfx fmt app.cfx > formatted.cfx
cfx fmt --check app.cfx
printf 'port=8080\n' | cfx fmt --mode cfx
```

Formatting normalizes whitespace around single-line assignment operators in
CONF, INI and CFX. It preserves other layout, comments, literal spelling, BOM
and line endings. Multiline assignments and inline contents are left alone.
The output is reparsed and checked for equal values and assertions.
`input-bytes` and `output-bytes` limits may be overridden with `--limit`.
Use `cfx query -- fmt` to pass an ambiguous query argument.

Normal formatting exits 0 on success and 2 on failure. With `--check`, exit
0 means unchanged, 1 means formatting differs, and 2 means failure. Check mode
emits no source. Diagnostics go to stderr.

## Semantic diff

`cfx diff [--mode MODE] [--json] LEFT RIGHT` compares decoded values and
type assertions. Auto mode resolves each filename independently. At most one
operand may be `-`, and stdin requires an explicit mode.

```sh
cfx diff old.cfx new.cfx
cfx diff --json old.conf new.cfx
printf 'port = 8080\n' | cfx diff --mode cfx app.cfx -
```

Exit 0 means equal, 1 means differences, and 2 means a usage or processing
failure. Inputs remain unchanged. Human output lists operations and paths
without values. JSON reports can contain sensitive configuration values.

Comments, spelling, and table order are ignored. Array order matters. Integer
and float kinds differ, and float comparison preserves the sign of zero.
Assertions are reported independently, including within added or removed
subtrees. Added or removed subtrees are reported as whole values. Reports are
not executable patches and do not detect moves.

JSON has version 1 and a `changes` array. Each record has `kind` (`value` or
`assertion`), `op` (`add`, `remove`, or `replace`), and `path`. Paths are arrays
of decoded string keys and integer indexes, with `[]` representing the root.
Records sort by path with prefixes first, then by kind. String keys sort in
UTF-8 order and indexes numerically.

```json
{"version":1,"changes":[{"kind":"value","op":"replace","path":["port"],"before":{"kind":"integer","value":"8080"},"after":{"kind":"integer","value":"9090"}}]}
```

Missing sides are omitted. Present values use a `kind` and `value` object.
Kinds are `null`, `boolean`, `string`, `integer`, `float`, `array`, and `table`.
Integers are decimal strings and floats are 16 hexadecimal digits containing
the IEEE 754 bits. Arrays contain typed values and tables map keys to typed
values. Null has a JSON null value. Assertion sides are lowercase strings.

Use repeatable `--limit NAME=VALUE` to bound `input-bytes` per operand,
`visited-elements` for comparison work, `results` for change count, and
`output-bytes` for the report. These use the same defaults and ceilings as
the query command. Use `cfx query -- diff` to pass an ambiguous query argument.

## Merge

`cfx merge [--mode MODE] [--output FORMAT] [--conflict POLICY] [--limit NAME=VALUE] FILE...`
merges configuration documents recursively and writes canonical output to
standard output. It requires at least two FILE operands, rejects empty paths,
and accepts `-` at most once for standard input. Standard input requires an
explicit concrete mode. Use `--` before operands beginning with a dash.

| Option | Behavior |
| --- | --- |
| `-m`, `--mode MODE` | Choose `auto`, `conf`, `ini`, or `cfx` for every input. The default is `auto`. |
| `-o`, `--output FORMAT` | Write `auto`, `conf`, `ini`, or `cfx`. The default is `auto`. |
| `--conflict POLICY` | Choose `last` (the default) or `error` for unequal assignments at one path. |
| `--limit NAME=VALUE` | Override `input-bytes`, `visited-elements`, or `output-bytes`. Repeat with a different name for each limit. |
| `-h`, `--help` | Show command help. |

A concrete `--mode` applies to every input. The default, `auto`, resolves each
named file independently from its case-insensitive `.conf`, `.ini`, or `.cfx`
extension and never inspects file contents; an unknown extension fails.
`--output auto` selects the common resolved input mode and is a usage error
when the inputs resolve to different modes. An explicit `conf`, `ini`, or `cfx`
output accepts any input-mode combination that the selected format can
represent. Output is always written to standard output, never to a file.

Merging starts from an empty root table and processes inputs in argument order.
Object keys are visited in sorted UTF-8 order. Under `last` (the default),
later present assignments replace earlier values. Under `error`, unequal
assignments at the same semantic path fail; equal assignments coalesce.
Equality is CFX type-sensitive recursive equality: integers differ from
floats, arrays compare in order, tables compare by keys independent of key
order, and null equals only null. Missing keys do not conflict. Arrays and all
non-table values, including null, replace as a whole; null is not deletion. A
table versus non-table conflict follows the same policy: fail under `error`,
or replace with the later value under `last`.

Assertions remain metadata, never ordinary keys. Each assignment path keeps
metadata from the input that supplies the winning value. Equal repeated values
coalesce: later assertion metadata replaces earlier metadata when present, and
absent later metadata does not erase metadata attached to the same equal value.
Replacing a subtree discards assertions at and below that path before the
winner's metadata is applied; assertions on unaffected paths remain. Every
resulting assertion is validated against the final merged value. A winning
assertion that is malformed, targets no value, or is incompatible with that
value fails the merge; it never falls back to an earlier assertion. Assertions
are validated even when the selected output dialect omits them, and CONF or INI
output cannot represent a result that retains assertions.

Diagnostics identify the input path and the deterministic semantic path using
the config package's quoted-key and array-index notation; they never include
configuration values. Nothing is written to standard output unless parsing,
merging, assertion validation, representability, and encoding all succeed.

The `input-bytes` limit bounds aggregate bytes read across all inputs,
including standard input. `visited-elements` bounds merge traversal, counting
each scalar, array, or table value visited once per input and once in the
result. `output-bytes` bounds emitted output. Merge defaults are 64 MiB for
input, 100,000 visited elements, and 64 MiB for output; the maximums are those
listed under [Resource limits](#resource-limits). Limits must be positive
decimal integers, and each limit name may be given once.

| Exit status | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Input, parse, merge, assertion, limit, representability, or output failure |
| `2` | Command-line usage error, including mixed input modes with `--output auto` |

Merge performs no environment expansion, includes, file writes, or array
concatenation.

```sh
tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT
printf '%s\n' 'port = 8080' >"$tmpdir/base.cfx"
printf '%s\n' 'port = 9090' 'enabled = true' >"$tmpdir/override.cfx"

# Later inputs win; root keys are emitted in sorted order.
cfx merge "$tmpdir/base.cfx" "$tmpdir/override.cfx"
# stdout:
# enabled = true
# port = 9090

# One operand may be stdin, with an explicit mode.
printf '%s\n' 'port = 7070' | cfx merge --mode cfx "$tmpdir/base.cfx" -
# stdout:
# port = 7070

# Mixed input modes require an explicit representable output.
printf '%s\n' 'host = localhost' >"$tmpdir/app.conf"
printf '%s\n' 'port = 8080' >"$tmpdir/app.cfx"
cfx merge --output cfx "$tmpdir/app.conf" "$tmpdir/app.cfx"
# stdout:
# host = "localhost"
# port = 8080

# Unequal assignments at one path fail under the error policy.
cfx merge --conflict error "$tmpdir/base.cfx" "$tmpdir/override.cfx"
# no stdout; exits 1
```
