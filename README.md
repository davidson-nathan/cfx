<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="icons/cfx-logo-horizontal-dark.svg">
    <img src="icons/cfx-logo-horizontal-light.svg" alt="CFX" width="116" height="40">
  </picture>
</h1>

<p align="center">
  Read and edit CONF, INI, and CFX files while preserving comments and formatting.
</p>

<p align="center">
  <a href="#quickstart">Quickstart</a> ·
  <a href="#install">Install</a> ·
  <a href="docs/using-in-vscode.md">VS Code</a> ·
  <a href="docs/public-api.md">API reference</a> ·
  <a href="docs/cfx-language-specification.md">Language specification</a>
</p>

CFX is a configuration library for reading and editing CONF, INI, and CFX files
in C, C++, Go, Rust, Python, and JavaScript/TypeScript. It provides consistent
value lookup and serialization, and preserves comments and formatting when you
edit an existing file.

The C++, Go, and Rust packages are native implementations. Python and
JavaScript/TypeScript use the C ABI from the C library. CFX handles typed values,
dotted paths, nested sections, inline tables, arrays, and arrays of tables.
Parsing is data-only: it does not follow include directives or expand
placeholders.

## Quickstart

Save this as `service.cfx`. The `[service]` section groups related settings,
and `---` separates the two entries in the `upstreams` array of tables.

```cfx
[service]
port = 8080
features = ["metrics", "tracing"]

[[upstreams]]
host = "primary.example"
---
host = "backup.example"
```

### Read a value in Python

With the [Python package](#install) installed, open the file and look up the
port by its path. The parser infers the format from the file extension.

```python
from cfx import parse_file

with parse_file("service.cfx") as config:
    port = config.lookup(["service", "port"]).integer
    print(port)  # 8080
```

### Query the same file from the command line

The [native SDK](#native-sdk) includes `cfx`. In a POSIX shell, select the
port and write it as a standalone configuration entry.

```sh
cfx query '{port: .service.port}' service.cfx
```

```cfx
port = 8080
```

See the [cfx guide](cmd/cfx/README.md) for filters, transformations, and output formats.

## Install

Choose a language guide for setup and examples.

| Language guide | Installation |
| --- | --- |
| [C17](docs/using-in-c.md) | Install the [SDK](#native-sdk) and link `cfx::c` with CMake. |
| [C++20](docs/using-in-cpp.md) | Install the [SDK](#native-sdk) and link `cfx::cpp` with CMake. |
| [Go 1.21+](docs/using-in-go.md) | `go get github.com/davidson-nathan/cfx/go` |
| [Rust 2021](docs/using-in-rust.md) | `cargo add cfx --git https://github.com/davidson-nathan/cfx.git --tag v0.2.0` |
| [Python 3.9+](docs/using-in-python.md) | Install a wheel with `python -m pip install ./FILE.whl` or [build from Git](#python-from-git). |
| [JavaScript / TypeScript](docs/using-in-javascript.md) (Node.js 20+) | `npm install @nathansan/cfx` |

To update the Go dependency, run
`go get github.com/davidson-nathan/cfx/go@latest`. The current module path
needs a new release. See the [Go guide](docs/using-in-go.md) for local
replacement instructions.

C, C++, Go, and Rust each have a native implementation. Python and the
[npm package](https://www.npmjs.com/package/@nathansan/cfx) use the C parser
through the [C ABI](docs/c-abi-specification.md). Both ship their native runtime
in prebuilt packages. The npm package also includes TypeScript declarations
for the same API, so JavaScript and TypeScript share one package and one
native runtime.

### Python from Git

Use a virtual environment with Git, a POSIX shell, CMake 3.16 or later, and
a C17 compiler. This command builds the C library locally.

```sh
python -m pip install "cfx @ git+https://github.com/davidson-nathan/cfx.git@v0.2.0#subdirectory=bindings/python"
```

### Native SDK

The installers download `cfx`, the C and C++ libraries, headers, and CMake
package files. Linux SDKs also include pkg-config metadata. See the
[release guide](docs/releases.md) for available archives.

**Linux and macOS**

```sh
curl -fsSL https://raw.githubusercontent.com/davidson-nathan/cfx/main/scripts/install.sh | sh
```

The default prefix is `~/.local`. The installer can add the CFX environment
to your shell profile. Otherwise, it prints a command to activate it manually.
Use `--prefix DIR` or `CFX_INSTALL_PREFIX` to change the destination.

To uninstall, run the command below. Add `--prefix DIR` if you used a custom
prefix, or `--dry-run` to preview the removal.

```sh
curl -fsSL https://raw.githubusercontent.com/davidson-nathan/cfx/main/scripts/install.sh | sh -s -- --uninstall
```

**Windows PowerShell**

```powershell
$installer = Join-Path $env:TEMP 'cfx-install.ps1'
Invoke-WebRequest https://raw.githubusercontent.com/davidson-nathan/cfx/main/scripts/install.ps1 -OutFile $installer
& $installer
```

Open a new terminal after installation. To uninstall, run
`& $installer -Uninstall`. Use `-Prefix` for a custom directory or `-DryRun`
to preview removal.

On Linux, custom prefixes may require adding `PREFIX/share` to
`XDG_DATA_DIRS` for file icons to appear.

## VS Code

Install [CFX from the Visual Studio Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
or run the following command.

```sh
code --install-extension nathansan.cfx
```

Open a `.cfx` file for syntax highlighting, completions, and snippets.
Run **CFX: Validate Document** to check the file with the bundled `cfx`,
or **Format Document** to normalize spacing.

See the [extension guide](editors/vscode/README.md) for examples.

## File formats

The same setting can have a different type depending on the file format.
For example, `port = 8080` produces a string in CONF and INI and an integer in CFX.

| Specification | Values | Structure |
| --- | --- | --- |
| [CONF](docs/conf-language-specification.md) | Raw strings | One level of sections |
| [INI](docs/ini-language-specification.md) | Raw or quoted strings | One level of sections |
| [CFX](docs/cfx-language-specification.md) | Strings, numbers, booleans, and null | Nested sections, dotted paths, arrays, inline tables, and arrays of tables |

The parser follows the linked dialects; it does not follow include directives
or expand placeholders. Other tools may interpret the same extensions
differently.
