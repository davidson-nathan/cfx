import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import * as cfx from "../wasm-dist/index.mjs";

await cfx.init({
  wasmBinary: await readFile(
    new URL("../wasm-dist/binding.wasm", import.meta.url),
  ),
});

test("Wasm parses bytes in each mode and preserves integer precision", () => {
  for (const mode of [cfx.Mode.CFX, cfx.Mode.CONF, cfx.Mode.INI]) {
    const text =
      mode === cfx.Mode.INI ? "[server]\nport = 8080\n" : "port = 8080\n";
    const config = cfx.parseBytes(new TextEncoder().encode(text), mode);
    try {
      assert.equal(config.mode, mode);
      const value = config.lookup(
        mode === cfx.Mode.INI ? "server/port" : "port",
      );
      assert.equal(value.value, mode === cfx.Mode.CFX ? 8080n : "8080");
      assert.equal(typeof config.encode(), "string");
    } finally {
      config.close();
    }
  }
});

test("Wasm edits preserve comments and check revisions", () => {
  const document = cfx.parseSyntaxBytes("# local\nport = 8080\n", cfx.Mode.CFX);
  try {
    const revision = document.revision;
    document.replaceScalar("port", cfx.Value.integer(9090n), revision);
    assert.match(document.render(), /# local\nport = 9090/);
    assert.throws(
      () => document.replaceScalar("port", cfx.Value.integer(1n), revision),
      cfx.CfxStaleRevisionError,
    );
  } finally {
    document.close();
  }
  assert.throws(() => document.render(), cfx.CfxClosedHandleError);
});

test("Wasm errors and browser file paths are explicit", () => {
  assert.throws(
    () => cfx.parseBytes("port =", cfx.Mode.CFX),
    cfx.CfxParseError,
  );
  assert.throws(
    () => cfx.parseBytes("port = 1", cfx.Mode.CFX, { inputBytes: 0 }),
    cfx.CfxResourceLimitError,
  );
  assert.throws(() => cfx.parseFile("config.cfx"), cfx.CfxIoError);
  const instance = new cfx.Instance();
  try {
    assert.throws(() => instance.parseSyntaxFile("config.cfx"), cfx.CfxIoError);
  } finally {
    instance.close();
  }
});

test("Wasm preserves the UTF-8 byte order mark when rendering", () => {
  const document = cfx.parseSyntaxBytes("\uFEFFport = 1\n", cfx.Mode.CFX);
  try {
    assert.equal(document.render(), "\uFEFFport = 1\n");
  } finally {
    document.close();
  }
});
