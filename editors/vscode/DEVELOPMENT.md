# Developing the CFX VS Code extension

## Run locally

Use Node.js 22+, Go 1.21+, and VS Code. Open an Extension Development Host
from the repository root with the `code` CLI.

```sh
code --extensionDevelopmentPath="$PWD/editors/vscode"
```

Open a `.cfx` file in the new window. Reload the window after changing the
extension code, manifest, grammar, language configuration, or snippets.

The development checkout has no bundled `cfxq`. To test validation, build it
from the repository root and set `cfx.executable` in VS Code User Settings
to the absolute path of the resulting executable.

```sh
go build -o build/cfxq ./cfxq
```

On Windows, use `build/cfxq.exe` for the output path.

## Test

Run the unit tests and Go parser equivalence checks from `editors/vscode`.

```sh
npm test
```

To run the extension-host smoke tests, make the VS Code `code` CLI available
on PATH and run the following from the same directory.

```sh
npm run test:host
```

The runner builds a temporary `cfxq` and opens an isolated VS Code profile.
Set `CFX_VSCODE_BIN` to use another VS Code executable. On headless Linux,
run `xvfb-run -a npm run test:host`.

## Package and verify

From `editors/vscode`, install the locked packaging dependencies and build
a VSIX. Packaging also requires Git and a POSIX shell available as `sh`.

```sh
npm ci --ignore-scripts
npm run package
```

The default target is the host platform. To build for another supported target,
pass `--target`, for example `npm run package -- --target win32-x64`.
Supported targets are `linux-x64`, `linux-arm64`, `darwin-x64`,
`darwin-arm64`, and `win32-x64`. The package includes the target's `cfxq`.
When building on the matching host, the script also checks the bundled CLI.

The VS Code build paths, relative to the repository root, are

```text
build/
├── packages/
│   └── vscode/
│       └── <target>/
│           └── cfx-<version>-<target>.vsix
└── staging/
    └── vscode/
        └── <target>-<temporary-suffix>/  # Removed after packaging
```

To smoke-test an installed VSIX, pass its absolute path from
`editors/vscode`.

```sh
npm run test:host -- --vsix /absolute/path/to/extension.vsix
```

The package version is derived from the repository's Git release tags.
Local development versions include the commit ID and dirty state.

Formatting invokes `cfxq fmt --mode cfx -` with the current document text.
Build the CLI as described above and set `cfx.executable` to its path when
testing formatting in a development checkout.
