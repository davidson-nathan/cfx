import { spawnSync } from "node:child_process";
const result = spawnSync(process.execPath, ["tests/spec.test.mjs"], {
  stdio: "inherit",
  env: { ...process.env, CFX_TEST_WASM: "1" },
});
if (result.error) throw result.error;
process.exitCode = result.status ?? 1;
