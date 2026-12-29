import assert from "node:assert/strict";
import * as api from "@nathansan/cfx";

assert.match(import.meta.resolve("@nathansan/cfx"), /wasm-dist\/index\.mjs$/);
await Promise.all([api.init(), api.init()]);
assert.equal(api.default.init, api.init);
const doc = api.parseBytes("port = 8080", api.Mode.CFX);
try {
  assert.equal(doc.lookup("port").value, 8080n);
} finally {
  doc.close();
}
