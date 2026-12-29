# Using CFX from JavaScript and TypeScript

## Install with npm

In a JavaScript or TypeScript project, install
[@nathansan/cfx](https://www.npmjs.com/package/@nathansan/cfx). JavaScript and
TypeScript use the same package, with ES module and CommonJS entry points and
declarations for both.

```sh
npm install @nathansan/cfx
```

Native release packages target Linux x64 and ARM64, macOS Intel and Apple
silicon, and Windows x64. No separate CFX SDK is required. Browser bundlers
select WebAssembly through the package's `browser` export condition.

Save this as `app.mjs` and run `node app.mjs`. For CommonJS, save it as
`app.cjs` and replace the import with:

```js
const { Mode, parseBytes } = require("@nathansan/cfx");
```

```js
import { Mode, parseBytes } from "@nathansan/cfx";

const config = parseBytes("port = 8080", Mode.CFX);
try {
  const port = config.lookup("port");
  if (port.kind === "integer") console.log(port.value); // 8080n
} finally {
  config.close();
}
```

## Browsers and Web Workers

Use the same package root and initialize it before parsing.

```ts
import { init, Mode, parseBytes } from "@nathansan/cfx";

await init();
const config = parseBytes("port = 8080", Mode.CFX);
try {
  console.log(config.lookup("port").value);
} finally {
  config.close();
}
```

Each worker initializes its own instance. The default Wasm bundle embeds the
binary. To load a separate binary, pass `init({ wasmBinary: bytes })` or
`init({ locateFile: () => wasmUrl })`. Browser file paths are unavailable.
Read a `File` with `await file.arrayBuffer()` and pass a `Uint8Array` to
`parseBytes` or `parseSyntaxBytes`.

## Bun and Deno

The package root uses the native backend in Bun and Deno. Smoke tests passed
on Linux x64 with Bun 1.5.0 and Deno 2.9.10. Deno's native loader requires
permissions. With the package installed in `node_modules`, run

```sh
deno run --node-modules-dir=manual --allow-read --allow-ffi --allow-sys \
  --allow-env=CFX_NODE_ADDON_PATH main.ts
```

For Wasm without native-addon permissions, import `@nathansan/cfx/wasm`
and call `await init()`. Node.js also exposes `init()`, which resolves
immediately after the native addon has loaded.

## TypeScript

Save the same example as `app.mts`. After the `kind` check, TypeScript
narrows `port.value` to `bigint`. Use TypeScript 5.2 or later for the
disposable resource declarations. In a fresh project, compile and run with

```sh
npm install --save-dev typescript
npx tsc app.mts --strict --module NodeNext --target ES2022 --outDir dist
node dist/app.mjs
```

## TypeScript declarations

`@nathansan/cfx` includes TypeScript declarations, so there is no separate
TypeScript package. The declarations describe the same runtime objects:
`parseBytes`, the document classes, the error classes, `Limits`, and the
`CfxValue` discriminated union. One package and one native module serve both
languages, so values, documents, and errors keep a single class identity. Use
the `kind` checks to narrow a `CfxValue`, and import types that exist only at
compile time with the `type` modifier, as in `import { type Limits } from
"@nathansan/cfx"`.

## Parse configuration from memory

`parseBytes` parses a document and returns a `Config` that owns a private
instance. `Instance` manages an explicit native instance; close it after its
documents.

```js
import { Mode, parseBytes } from "@nathansan/cfx";

const config = parseBytes("port = 8080\n", Mode.CONF);
try {
  const port = config.lookup("port");
  if (port.kind !== "string") throw new Error("port is not a string");
  console.log(port.value);
} finally {
  config.close();
}
```

`Mode.CONF`, `Mode.INI`, and `Mode.CFX` are valid for in-memory parsing;
`Mode.AUTO` is valid only for file parsing. Lookup paths accept a `/`-separated
string or an array of decoded key components. Arrays use decimal indices.

CFX `integer` values use `bigint`, preserving the full signed 64-bit range.
`float` values expose the finite `value` and the exact IEEE-754 `floatBits`
bigint, so `-0.0` and `+0.0` remain distinct.

See the [runnable example](../bindings/javascript/examples) and its [expected stdout](../tests/fixtures/examples/javascript/basic.stdout).

## Read a configuration file

`parseFile` and `parseSyntaxFile` accept `Mode.AUTO` (the default) and select
the grammar from the `.conf`, `.ini`, or `.cfx` extension without regard to
case. An explicit mode overrides the extension. File I/O failures raise
`CfxIoError` with an unpositioned `io-failure` category and the source filename.

```js
import { parseFile } from "@nathansan/cfx";

const config = parseFile("settings.CFX");
try {
  console.log(config.mode);
} finally {
  config.close();
}
```

## Format selection

Byte parsers require a concrete mode and raise `CfxInvalidModeError` for
`Mode.AUTO`. File parsers accept `Mode.AUTO` or an explicit mode:

| Mode | Grammar |
| --- | --- |
| `Mode.CONF` | CONF |
| `Mode.INI` | INI |
| `Mode.CFX` | CFX |
| `Mode.AUTO` | File parsers only; inferred from the extension |

## Edit a value while preserving formatting

`parseSyntaxBytes` and `parseSyntaxFile` return a `SyntaxDocument` with all
eleven edit operations. Pass `expectedRevision` to detect concurrent changes;
omitting it uses the current revision.

```js
import { Mode, Value, parseSyntaxBytes } from "@nathansan/cfx";

const doc = parseSyntaxBytes('host = "example.com"\nport = 8080\n', Mode.CFX);
try {
  doc.replaceScalar(["host"], Value.string("example.org"));
  doc.replaceScalar(["port"], Value.integer(9090n));
  doc.insertAssignment(["debug"], Value.boolean(true));
  doc.createSection(["cache"]);
  doc.insertAssignment(["cache", "size"], Value.integer(100n));
  console.log(doc.render());
} finally {
  doc.close();
}
```

A successful edit that changes the source increments `revision` and invalidates
previously returned `Value` snapshots. Access values again through `lookup` or
`root`. A stale revision raises `CfxStaleRevisionError`.

## Limits and errors

`Limits` accepts the nine resource dimensions as `bigint` or safe integer
numbers. Omitted dimensions keep the C ABI defaults; an explicit `0n` enforces a
zero cap.

```js
import { type Limits, Mode, parseBytes } from "@nathansan/cfx";

const limits: Limits = { inputBytes: 64n };
const config = parseBytes("port = 8080\n", Mode.CONF, limits);
try {
  console.log(config.encode());
} finally {
  config.close();
}
```

Parse failures throw a `CfxError` subclass carrying `status`, `category`,
`message`, optional `position`, optional `firstPosition`, and optional
`filename`. `valueEqual` compares kinds strictly and ignores assertions;
`documentEqual` also compares recursive CFX assertion metadata. Strings from
CONF and INI are never coerced, and `toPlainObject()` is opt-in and lossy for
metadata and numeric kinds.

Close handles with `.close()` or `[Symbol.dispose]()` (supporting TypeScript
`using` declarations). `Instance.close()` raises `CfxAbiMisuseError` while child
documents are live and keeps the instance valid.

## Public API surface

| Module entry | Exports |
| --- | --- |
| `@nathansan/cfx` | `init`, `Instance`, `Config`, `SyntaxDocument`, `parseBytes`, `parseFile`, `parseSyntaxBytes`, `parseSyntaxFile` |
| Values | `Mode`, `ValueKind`, `Value`, `valueEqual`, `documentEqual`, and the `CfxValue` discriminated union |
| Errors | `Status`, `ErrorCategory`, `CfxError` and focused subclasses such as `CfxParseError`, `CfxStaleRevisionError`, and `CfxAddonLoadError` |

See the [C ABI specification](c-abi-specification.md) for ownership and
lifetime rules.
