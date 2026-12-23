# Example output fixtures

Each language has a `basic.stdout` file containing the expected stdout of its
standalone parsing example. JavaScript's ESM, CommonJS and TypeScript examples
share the same fixture.

| Language | Example source |
| --- | --- |
| C | [main.c](../../../c/examples/main.c) |
| C++ | [main.cpp](../../../cpp/examples/main.cpp) |
| Go | [main.go](../../../go/examples/main.go) |
| Rust | [main.rs](../../../rust/examples/src/main.rs) |
| Python | [basic.py](../../../bindings/python/examples/basic.py) |
| JavaScript / TypeScript | [examples](../../../bindings/javascript/examples/) |

Run `make cross-test` to build and verify the examples along with the shared
specification tests. C and C++ also check their example output through CTest.
The output checker compares the full stdout, including the final newline.
Windows CRLF output is normalized to LF.

When adding an example, place its expected output in
`tests/fixtures/examples/<language>/<name>.stdout` and register it with the
relevant test runner. The fixtures cover the standalone programs listed here.
