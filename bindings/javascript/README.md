# CFX for Node.js

Read and edit **CFX (Config Format eXtended)**, INI, and CONF files from
JavaScript or TypeScript. Update individual fields while preserving comments
and formatting.

## Install

```sh
npm install @nathansan/cfx
```

Requires Node.js 20 or later. The package supports ES modules and CommonJS
and includes TypeScript declarations for both entry points.

See the [JavaScript and TypeScript guide](https://github.com/nathansandev/cfx/blob/main/docs/using-in-javascript.md)
for TypeScript examples.

## Native requirements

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

[Language specification](https://github.com/nathansandev/cfx/blob/main/docs/cfx-language-specification.md) · [Report an issue](https://github.com/nathansandev/cfx/issues)
