# Using CFX in Visual Studio Code

The CFX extension provides editing support for `.cfx` files and runs the CFX
CLI for formatting, validation, and configuration operations.

## Install and configure

Install **CFX** from the Visual Studio Marketplace or run

```sh
code --install-extension nathansan.cfx
```

The extension includes a platform-specific CLI for Linux x64 and ARM64,
macOS Intel and Apple silicon, and Windows x64. To use a different build,
set `cfx.executable` in User Settings to the full path of the executable.
Run **CFX: Check CLI** to verify formatting and validation support.

## Edit a document

Open a `.cfx` file and use **Ctrl+Space** to request completions. Suggestions
include known section and key names, type assertions, and values. The
extension remembers bounded lists of names from saved files in each workspace
folder. It does not save values to completion history.

Use **Outline** and **Go to Symbol in Editor** to navigate the document.
**Go to Symbol in Workspace** searches CFX declarations across workspace files.
Hover over a key to see its path and type. **Go to Definition** can navigate
from a key to an enclosing section declaration.

**Find All References** lists declarations with the same path. CFX has no
cross-file reference syntax, so matching paths may represent independent
settings. **Rename Symbol** changes an unambiguous leaf assignment in the
current file. It does not rename other files or entire sections.

Sections, array entries, multiline values, and block comments can be folded.
**Expand Selection** moves through key, value, line, and section ranges.
**Quick Fix** can correct or remove a type assertion, insert a missing equals
sign or value, close a section header or simple string, and remove a duplicate
scalar assignment. The extension validates the entire proposed document before
applying the edit. If other errors remain, validation blocks the edit until the
complete document is valid.

## Format and validate

**Format Document** sends the current text to `cfx fmt`. The formatter adjusts
spacing around single-line assignments while preserving comments and other
layout. To format on save, add the following to your settings

```json
{
  "[cfx]": {
    "editor.formatOnSave": true
  }
}
```

The default `cfx.validation` setting is `live`. Set it to `save` to validate
on save or `off` to validate manually. **CFX: Validate Document** runs a
check at any time. The CFX status indicator shows the latest result and opens
manual validation when selected.

Errors appear in **Problems**. Duplicate declarations can include a related
location for the first declaration. **CFX: Check Formatting** reports whether
the current text needs formatting without modifying it.

## Compare and merge

Open the document to compare and run **CFX: Compare Configurations**. Choose
a saved CFX file as the baseline. The result lists value and assertion changes.
Comments and formatting do not affect the comparison.

Run **CFX: Merge Configurations** to select saved CFX files. Choose whether
conflicting values should fail or the last value should win, then select the
files in order. The merged output opens in a new document for review.

## Query and edit values

**CFX: Run Query** evaluates an expression against the active document,
including unsaved changes. Select query text before running the command to
prefill the prompt. When the selection is in another editor, choose an open
CFX document as the input. Recent successful queries are available during the current
extension session.

For example, with a `service` section containing a `port` key, enter

```text
{port: .service.port}
```

The result opens in a new document. Queries produce canonical configuration
output and may omit comments and assertions.

**CFX: Set Value** and **CFX: Delete Key** accept key paths such as
`service.port`. Set Value also accepts a CFX literal such as `9090` or
`"localhost"`. Changes are applied to the editor and can be undone. The CLI
rejects invalid edits and edits to members of inline containers.

## Convert and validate a workspace

**CFX: Convert Configuration** accepts an open CFX, CONF, or INI file and
opens canonical output in a new document after confirmation. CONF and INI support string values and a
single section level. Conversion may omit comments and type assertions.
Unrepresentable values cause the command to fail.

**CFX: Validate Workspace** checks CFX files found in the workspace and
reports errors in Problems. The scan excludes `node_modules`, `.git`, and
`build` directories and stops if it finds more than 5,000 files. Open
documents are checked using their current text.

## Troubleshooting

Run **CFX: Check CLI** if formatting or validation is unavailable. Check
`cfx.executable` and use **CFX: Show Output** for tool information. Formatting
leaves the document unchanged if the CLI fails, times out, or the document
changes during the operation.

See the [CLI guide](../cmd/cfx/README.md) for command options and the
[language specification](cfx-language-specification.md) for syntax and types.
