# CFX for JavaScript and TypeScript

Read and edit **CFX (Config Format eXtended)**, INI, and CONF files from
JavaScript or TypeScript. Update individual fields while preserving comments
and formatting.

## Install

```sh
npm install @nathansan/cfx
```

The native backend requires Node.js 20 or later, or a compatible Bun or
Deno runtime. The package supports ES modules and CommonJS and includes
TypeScript declarations for both entry points.

See the [JavaScript and TypeScript guide](../../docs/using-in-javascript.md)
for TypeScript examples.

## Node.js native requirements

The native addon uses Node-API and loads the prebuilt binary for your platform.

| Requirement | Support |
| --- | --- |
| Node.js | 20 or later |
| `linux-x64`, `linux-arm64` | glibc 2.14 or later. musl-based distributions such as Alpine Linux are unsupported. |
| `darwin-x64`, `darwin-arm64` | Supported |
| `win32-x64` | Supported |
| `win32-arm64` | Installs but is unsupported |

## Read a configuration file

Given a file named `service.cfx` with these settings,

```cfx
[server]
host = "localhost"
port = 8080
```

use a slash to separate the section name from the key.

```js
import { parseFile } from "@nathansan/cfx";

const config = parseFile("service.cfx");
try {
  const port = config.lookup("server/port");
  if (port.kind === "integer") {
    console.log(port.value); // 8080n
  }
} finally {
  config.close();
}
```

CFX integers use JavaScript `bigint` to preserve all 64 bits. For CommonJS, use `const { parseFile } = require("@nathansan/cfx")`.

## Edit a value and keep the comment

```js
import { Mode, parseSyntaxBytes, Value } from "@nathansan/cfx";

const doc = parseSyntaxBytes("# Local server\nport = 8080\n", Mode.CFX);
try {
  doc.replaceScalar(["port"], Value.integer(9090n));
  console.log(doc.render());
} finally {
  doc.close();
}
```

The rendered text keeps the original comment.

```cfx
# Local server
port = 9090
```

## Choose a parser

| Input | Read values | Edit the original text |
| --- | --- | --- |
| File path | `parseFile` | `parseSyntaxFile` |
| String or Uint8Array | `parseBytes` | `parseSyntaxBytes` |

File parsers infer the format from the extension. For in-memory input, specify
`Mode.CFX`, `Mode.INI`, or `Mode.CONF`. Use `encode()` for normalized output
and `render()` for edits that retain the source layout. Call `close()` when
you finish using a document to release native resources.

[Language specification](../../docs/cfx-language-specification.md) · [Report an issue](https://github.com/davidson-nathan/cfx/issues)

## Browsers and WebAssembly

Import the package root and initialize it once. Browser builds select
WebAssembly automatically. For example, with Vite

```ts
import { init, Mode, parseBytes, parseSyntaxBytes, Value } from "@nathansan/cfx";

await init();
const doc = parseSyntaxBytes("# local server\nport = 8080\n", Mode.CFX);
try {
  doc.replaceScalar("port", Value.integer(9090n));
  console.log(doc.render());
} finally {
  doc.close();
}
```

Use `parseBytes` or `parseSyntaxBytes` with a browser File:

```ts
const bytes = await file.arrayBuffer();
const config = parseBytes(new Uint8Array(bytes), Mode.CFX);
try {
  console.log(config.root.toPlainObject());
} finally {
  config.close();
}
```

The browser cannot open arbitrary filesystem paths. `parseFile` and
`parseSyntaxFile` report an I/O error in the Wasm backend. Specify the mode
when reading bytes. The entry point also works in Web Workers, with a separate
initialization per worker.

The default bundle embeds the Wasm bytes. To load the separate
`binding.wasm` asset, use `init({ locateFile: (path) => yourWasmUrl })` or
`init({ wasmBinary: bytes })`.

### Build from source

Activate Emscripten 4.0.23 and install CMake and a C build tool. In this
directory run

```sh
npm ci
npm run build:wasm
npm run test:wasm
```

The build produces `wasm-dist/index.mjs` and `wasm-dist/binding.wasm`.
Import `index.mjs` directly as an ES module. Node.js selects the native addon
automatically, and its `init()` resolves immediately. Use
`@nathansan/cfx/wasm` to explicitly select Wasm in any environment.

## Bun and Deno

The package root selects the native addon in Bun and Deno. Both were smoke
tested on Linux x64 with Bun 1.5.0 and Deno 2.9.10. Native availability depends
on the platform and runtime's Node-API compatibility. The browser entry
point uses Wasm automatically when a bundler selects the `browser` condition.

For Deno with packages installed in `node_modules`, the native loader needs
read, FFI, system, and environment permissions. For example

```sh
deno run --node-modules-dir=manual --allow-read --allow-ffi --allow-sys   --allow-env=CFX_NODE_ADDON_PATH main.ts
```

To use Wasm without native-addon permissions, import `@nathansan/cfx/wasm`
and call `await init()`. Browser and Wasm users must initialize before parsing.
