import { chmodSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { execFileSync, spawnSync } from "node:child_process";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const editor = dirname(fileURLToPath(import.meta.url));
const root = resolve(editor, "../..");
const args = process.argv.slice(2);
const option = (name, fallback) => {
  const index = args.indexOf(name);
  return index < 0 ? fallback : args[index + 1];
};
const target = option("--target", `${process.platform}-${process.arch}`);
const targets = {
  "linux-x64": { goos: "linux", goarch: "amd64", executable: "cfx" },
  "linux-arm64": { goos: "linux", goarch: "arm64", executable: "cfx" },
  "darwin-x64": { goos: "darwin", goarch: "amd64", executable: "cfx" },
  "darwin-arm64": { goos: "darwin", goarch: "arm64", executable: "cfx" },
  "win32-x64": { goos: "windows", goarch: "amd64", executable: "cfx.exe" },
};
const platform = targets[target];
if (!platform) throw new Error(`Unsupported VS Code target: ${target}`);

const versionEnv = { ...process.env };
if (versionEnv.CFX_VERSION_TAG) {
  versionEnv.CFX_VERSION_COMMIT ||= execFileSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_DIRTY ||= "0";
  versionEnv.CFX_VERSION_DISTANCE ||= execFileSync("git", ["rev-list", "--count", `${versionEnv.CFX_VERSION_TAG}..HEAD`], { cwd: root, encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_COMMIT_COUNT ||= execFileSync("git", ["rev-list", "--count", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
}
const version = execFileSync("sh", ["tools/cfx-version.sh", "--full"], { cwd: root, encoding: "utf8", env: versionEnv }).trim();
const output = resolve(option("--out", resolve(root, "build/packages/vscode", target, `cfx-${version}-${target}.vsix`)));
mkdirSync(dirname(output), { recursive: true });
const staging = resolve(root, "build/staging/vscode");
mkdirSync(staging, { recursive: true });
const work = mkdtempSync(resolve(staging, target + "-"));
const stage = resolve(work, "extension");
mkdirSync(stage);
try {
  for (const entry of [".vscodeignore", "README.md", "LICENSE", "out",
    "language-configuration.json", "snippets", "syntaxes"]) {
    cpSync(resolve(editor, entry), resolve(stage, entry), { recursive: true });
  }
  const changelog = resolve(root, "CHANGELOG.md");
  if (existsSync(changelog)) cpSync(changelog, resolve(stage, "CHANGELOG.md"));
  mkdirSync(resolve(stage, "icons"), { recursive: true });
  cpSync(resolve(root, "icons/cfx-dark-background.png"), resolve(stage, "icons/cfx-dark-background.png"));
  cpSync(resolve(editor, "icons/cfx-light-tab.png"), resolve(stage, "icons/cfx-light-tab.png"));
  cpSync(resolve(editor, "icons/cfx-dark-tab.png"), resolve(stage, "icons/cfx-dark-tab.png"));
  const manifest = JSON.parse(readFileSync(resolve(editor, "package.json"), "utf8"));
  manifest.version = version;
  manifest.icon = "./icons/cfx-dark-background.png";
  const cfxLanguage = manifest.contributes.languages.find(({ id }) => id === "cfx");
  cfxLanguage.icon = {
    light: "./icons/cfx-light-tab.png",
    dark: "./icons/cfx-dark-tab.png",
  };
  delete manifest.scripts;
  delete manifest.devDependencies;
  writeFileSync(resolve(stage, "package.json"), JSON.stringify(manifest, null, 2) + "\n");
  const binary = resolve(stage, "bin", platform.executable);
  mkdirSync(dirname(binary));
  if (process.env.CFX_VSCODE_BINARY) {
    cpSync(process.env.CFX_VSCODE_BINARY, binary);
  } else {
    // Supply the generated version through a Go overlay so packaging never
    // overwrites an existing generated file in the checkout.
    const generated = resolve(work, "version_generated.go");
    writeFileSync(generated, `//go:build cfx_version_generated\n\npackage cfx\n\nfunc Version() string { return ${JSON.stringify(version)} }\n`);
    const overlay = resolve(work, "overlay.json");
    writeFileSync(overlay, JSON.stringify({ Replace: { [resolve(root, "go/version_generated.go")]: generated } }));
    execFileSync("go", ["build", "-overlay", overlay, "-trimpath", "-tags", "cfx_version_generated",
      "-ldflags=-s -w", "-o", binary, "./cmd/cfx"], {
      cwd: root, stdio: "inherit",
      env: { ...versionEnv, CGO_ENABLED: "0", GOOS: platform.goos, GOARCH: platform.goarch },
    });
  }
  chmodSync(binary, 0o755);
  // Release builds run on matching hosts, where the bundled CLI can be exercised.
  if (target === `${process.platform}-${process.arch}`) {
    for (const [input, status] of [["port:int=8080", 0], ["a=1\na=2", 1], ['port:int="bad"', 1]]) {
      const result = spawnSync(binary, ["validate", "--mode", "cfx", "--json", "-"], {
        input, encoding: "utf8", timeout: 15000,
      });
      if (result.status !== status || (JSON.parse(result.stdout).valid !== (status === 0))) {
        throw new Error(`Bundled cfx failed validation: ${result.error || result.stderr}`);
      }
    }
  }
  const vsce = resolve(editor, "node_modules/@vscode/vsce/vsce");
  execFileSync(process.execPath, [vsce, "package", "--no-dependencies", "--target", target, "--out", output], {
    cwd: stage, stdio: "inherit", env: versionEnv,
  });
} finally {
  console.log(`VS Code packaging files retained at ${work}`);
}
