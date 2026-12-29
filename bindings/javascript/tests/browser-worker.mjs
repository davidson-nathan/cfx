import * as api from "../wasm-dist/index.mjs";
try {
  await api.init();
  const document = api.parseBytes("port = 8080", api.Mode.CFX);
  try {
    if (document.lookup("port").value !== 8080n)
      throw new Error("Incorrect worker value");
  } finally {
    document.close();
  }
  self.postMessage({ ok: true });
} catch (error) {
  self.postMessage({ ok: false, error: error.stack ?? String(error) });
}
