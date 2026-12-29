import { init as rootInit } from "@nathansan/cfx";
import cfx, { init, Mode, parseBytes, Value } from "../wasm/entry.mjs";
const ready: Promise<void> = init();
const doc = parseBytes("port = 8080", Mode.CFX);
doc.close();
Value.integer(8080n);
cfx.Value.string("example");
void ready;

const rootReady: Promise<void> = rootInit();
void rootReady;
