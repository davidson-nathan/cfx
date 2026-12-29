# CFX for Visual Studio Code

Edit and validate Config Format eXtended (`.cfx`) files directly in VS Code.
Navigate declarations, fix common errors, and compare or modify configurations
from the editor.

## Installation

Install [CFX from the Visual Studio Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
or run

```sh
code --install-extension nathansan.cfx
```

Alternatively, download the VSIX for your platform from
[GitHub Releases](https://github.com/davidson-nathan/cfx/releases) and run
**Extensions: Install from VSIX...** in the Command Palette.

Requires VS Code 1.85 or newer. The extension bundles the CFX CLI for Linux
x64 and arm64, macOS x64 and arm64, and Windows x64. For other platforms, see
[Set up the CLI](#set-up-the-cli).

## Get started

1. Open a `.cfx` file or create one with the example below.
2. Review errors in **Problems** as you edit.
3. Use **Outline** to browse sections and keys, or run **CFX: Check CLI** to
   verify formatting and validation support.

```cfx
[service]
port:int = 8080
enabled:bool = true

[[upstreams]]
host = "primary.example"
---
host = "backup.example"
```

## Feature highlights and improvements

- **Quick Fixes** suggest corrections for supported type errors, missing
  punctuation or values, unclosed headers or strings, and duplicate scalar
  assignments. The proposed document is validated before a fix is applied.
- **Workspace navigation** finds declarations with matching paths and searches
  symbols across CFX files.
- **Context-aware completion** suggests keys, sections, type assertions, and
  values. Saved key and section names are remembered per workspace folder.
- **Configuration tools** compare, merge, query, convert, and edit values from
  the Command Palette.
- **Validation and formatting** support live checks, workspace validation,
  formatting checks, and Format on Save.
- **Semantic highlighting** distinguishes section paths, keys, type assertions,
  and scalar values. **Inlay hints** show inferred value types for untyped keys,
  including recognizable inline table entries.

## Edit and navigate

Use **Ctrl+Space** to request suggestions. Type a snippet prefix such as
`cfx-section` or `cfx-type` to insert a section or typed assignment. Other
prefixes include `cfx`, `cfx-array-table`, and `cfx-multiline`. Press **Tab**
to move between snippet fields.

Use **Go to Definition** to navigate to an enclosing section when available.
Hover over a declaration to see its path and type information. **Go to Symbol
in Workspace** searches CFX declarations across the workspace.

**Find All References** lists declarations with the same path. Matching paths
in different files may represent independent settings. **Rename Symbol**
renames a unique leaf assignment in the current document. Sections and other
files are outside the rename scope.

Sections, array entries, multiline values, and block comments can be folded.
**Expand Selection** grows a selection through the surrounding structure.
For supported diagnostics, open **Quick Fix** from the lightbulb or press
**Ctrl+.** (**Cmd+.** on macOS). If other errors remain, fix them first so the
complete document can pass validation.

## Format and validate

Run **CFX: Format Document** or **Format Document** to format the current text,
including unsaved edits. Formatting adjusts spacing around single-line
assignments and preserves comments and other layout. To format on save, add
the following to your VS Code settings.

```json
{
  "[cfx]": {
    "editor.formatOnSave": true
  }
}
```

Validation runs as you type by default. Select the CFX status indicator or run
**CFX: Validate Document** to check the active document. **CFX: Check Formatting**
reports whether formatting is needed without changing the text.

## Manage configurations

Run these commands from the Command Palette.

| Command | Purpose |
| --- | --- |
| **CFX: Compare Configurations** | Compare the active text with a saved CFX file. Comments and formatting are ignored. |
| **CFX: Merge Configurations** | Choose saved files, their order, and a conflict policy. Review the result in a new document. |
| **CFX: Run Query** | Run a query against the active text and open the result in a new document. |
| **CFX: Set Value** | Set an assignment using a key path and CFX literal. |
| **CFX: Delete Key** | Delete an assignment by key path. |
| **CFX: Convert Configuration** | Convert an open CFX, CONF, or INI document to a new document. |
| **CFX: Validate Workspace** | Check workspace CFX files and report errors in Problems. |

For example, run **CFX: Set Value**, select `service.port`, and enter `9090`.
Set and delete edits can be undone in VS Code. For the example above,
**CFX: Run Query** accepts `{port: .service.port}`. Selected text can prefill
the query prompt.

Queries and conversions produce canonical output and may omit comments and
type assertions. CONF and INI support string values and one section level.
Conversion fails when the target format cannot represent a value.

Workspace validation excludes `node_modules`, `.git`, and `build` directories
and stops if more than 5,000 CFX files are found.

## Set up the CLI

The bundled CLI is used by default on supported platforms. To use another
installation, set `cfx.executable` to its full path in **Settings**. When no
path is set and a bundled CLI is unavailable, the extension searches PATH.
Run **CFX: Check CLI** to verify the selected executable.

For remote sessions, the executable must be available on the extension host.

## Settings

| Setting | Default | Description |
| --- | --- | --- |
| `cfx.executable` | `""` | Full path to a compatible CFX CLI. |
| `cfx.validation` | `live` | Use `live` while editing, `save` to validate on save, or `off` for manual validation. |

## Troubleshooting

- **Formatting or validation is unavailable:** Run **CFX: Check CLI**, then
  check `cfx.executable` if needed.
- **A command fails:** Run **CFX: Show Output** for details. Check the active
  document and any errors in **Problems**.
- **Formatting did not apply:** The document stays unchanged if the CLI fails
  or the text changes during formatting.

## Develop the extension

From the repository root, install the locked dependencies and build a VSIX
for the host platform.

```sh
pnpm --dir editors/vscode install --frozen-lockfile
make package-vscode
```

Packages are written to `build/packages/vscode/<target>/`. Select a target
with `make package-vscode VS_CODE_TARGET=linux-x64`, or use
`VS_CODE_TARGET=all` to package all supported targets.

Run `pnpm --dir editors/vscode run watch` for watch mode. Run
`make test-vscode` for unit tests or `make test-vscode HOST=1` for
extension-host tests with VS Code installed.

[CLI guide](https://github.com/davidson-nathan/cfx/blob/main/cmd/cfx/README.md) ·
[Language specification](https://github.com/davidson-nathan/cfx/blob/main/docs/cfx-language-specification.md) ·
[Report an issue](https://github.com/davidson-nathan/cfx/issues)

## Source layout

Production TypeScript lives in `src/` and compiles to `out/`. Diagnostic
explanations live in `diagnostic-guidance.ts`, corrective edits in
`quick-fixes.ts`, and CLI recovery messages in `error-guidance.ts`.
Unit tests live in `test/` and run with `npm test` from this directory or
`make test-vscode` from the repository root. Extension-host tests use `make test-vscode HOST=1`.
