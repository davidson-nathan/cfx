// Assemble a publishable copy without changing the development manifests.
import { renameSync, cpSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { resolve } from "node:path";

const versionEnv = { ...process.env };
if (versionEnv.CFX_VERSION_TAG) {
  versionEnv.CFX_VERSION_COMMIT ||= execFileSync("git", ["rev-parse", "HEAD"], { encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_DIRTY ||= "0";
  versionEnv.CFX_VERSION_DISTANCE ||= execFileSync("git", [
    "rev-list", "--count", `${versionEnv.CFX_VERSION_TAG}..HEAD`,
  ], { encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_COMMIT_COUNT ||= execFileSync("git", ["rev-list", "--count", "HEAD"], {
    encoding: "utf8",
  }).trim();
}
const version = execFileSync("sh", ["tools/cfx-version.sh", "--full"], {
  encoding: "utf8",
  env: versionEnv,
}).trim();
const packageRoot = resolve(process.env.CFX_PACKAGE_ROOT || "build/packages");
const output = resolve(packageRoot, "npm");
const staging = resolve("build/staging");
mkdirSync(staging, { recursive: true });
const stage = process.env.CFX_PACKAGE_STAGE
  ? resolve(process.env.CFX_PACKAGE_STAGE)
  : mkdtempSync(resolve(staging, "npm-"));
mkdirSync(output, { recursive: true });
if (process.env.CFX_PACKAGE_STAGE) mkdirSync(stage, { recursive: false });
const js = "bindings/javascript";
const manifest = JSON.parse(readFileSync(js + "/package.json"));
const platforms = {
  "linux-x64": { os: "linux", cpu: "x64" },
  "linux-arm64": { os: "linux", cpu: "arm64" },
  "darwin-x64": { os: "darwin", cpu: "x64" },
  "darwin-arm64": { os: "darwin", cpu: "arm64" },
  "win32-x64": { os: "win32", cpu: "x64" },
};
const targets = (process.env.CFX_PACKAGE_TARGETS || Object.keys(platforms).join(","))
  .split(",").map((target) => target.trim()).filter(Boolean);
if (!targets.length || new Set(targets).size !== targets.length || targets.some((target) => !platforms[target])) {
  throw new Error("CFX_PACKAGE_TARGETS must contain unique supported targets: " + Object.keys(platforms).join(", "));
}
const prebuildRoot = resolve(process.env.CFX_NATIVE_PREBUILDS || js + "/prebuilds");
for (const platform of targets) {
  const addon = resolve(prebuildRoot, platform, "cfx_napi.node");
  if (!existsSync(addon)) {
    throw new Error(`Missing native module for ${platform}: ${addon}`);
  }
}
for (const dir of ["src", "types"]) cpSync(js + "/" + dir, stage + "/" + dir, { recursive: true });
const hasWasm = ["index.mjs", "binding.wasm"].every(name => existsSync(resolve(js, "wasm-dist", name)));
if (process.env.CFX_REQUIRE_WASM === "1" && !hasWasm) {
  throw new Error("Missing browser bundle. Run npm ci and npm run build:wasm in bindings/javascript.");
}
if (hasWasm) {
  cpSync(js + "/wasm-dist", stage + "/wasm-dist", { recursive: true });
  mkdirSync(stage + "/wasm");
  cpSync(js + "/wasm/entry.d.mts", stage + "/wasm/entry.d.mts");
} else {
  delete manifest.exports["./wasm"];
    delete manifest.exports["."].browser;
  manifest.files = manifest.files.filter(name => !name.startsWith("wasm"));
}

for (const platform of targets) {
  const relative = "/prebuilds/" + platform + "/cfx_napi.node";
  mkdirSync(resolve(stage, "prebuilds", platform), { recursive: true });
  cpSync(resolve(prebuildRoot, platform, "cfx_napi.node"), stage + relative);
}
for (const key of ["private", "scripts", "devDependencies"]) delete manifest[key];
manifest.version = version;
// npm evaluates these lists independently. The loader selects the exact pair.
if (!hasWasm) {
  manifest.os = [...new Set(targets.map((target) => platforms[target].os))];
  manifest.cpu = [...new Set(targets.map((target) => platforms[target].cpu))];
}
writeFileSync(stage + "/package.json", JSON.stringify(manifest, null, 2));
cpSync("LICENSE", stage + "/LICENSE");
cpSync(js + "/README.md", stage + "/README.md");
execFileSync("npm", ["pack", "--ignore-scripts", "--pack-destination", output],
             { cwd: stage, stdio: "inherit" });
renameSync(resolve(output, `nathansan-cfx-${version}.tgz`), resolve(output, `cfx-npm-${version}.tgz`));
