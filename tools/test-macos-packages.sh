#!/usr/bin/env bash
# Verify the actual Node and VS Code packages on each macOS architecture.
set -euo pipefail
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
[[ $(uname -s) == Darwin ]] || { echo "macOS is required" >&2; exit 2; }
target=$(node -p "process.platform + '-' + process.arch")
case "$target" in
  darwin-x64) arch=x86_64 ;;
  darwin-arm64) arch=arm64 ;;
  *) echo "Unsupported Node target: $target" >&2; exit 2 ;;
esac
mkdir -p build
work=$(mktemp -d "$root/build/macos-packages.XXXXXXXX")
echo "Package verification artifacts: $work"
export CFX_VERSION_TAG=v0.0.0
CFX_VERSION_COMMIT=$(git rev-parse HEAD)
export CFX_VERSION_COMMIT CFX_VERSION_DIRTY=0 CFX_VERSION_DISTANCE=0 CFX_VERSION_COMMIT_COUNT=0

node bindings/javascript/scripts/build-native.mjs --build-dir "$work/native"
[[ $(lipo -archs "$work/native/cfx_napi.node") == "$arch" ]]
mkdir -p "$work/prebuilds/$target"
cp "$work/native/cfx_napi.node" "$work/prebuilds/$target/"
CFX_NATIVE_PREBUILDS="$work/prebuilds" CFX_PACKAGE_TARGETS="$target" \
  CFX_PACKAGE_ROOT="$work/packages" node tools/package-release.mjs
mkdir -p "$work/unpacked"
set -- "$work/packages/npm/"*.tgz
[[ $# -eq 1 && -f $1 ]]
tar -xzf "$1" -C "$work/unpacked"
node - "$work/unpacked/package" <<'NODE'
const assert = require("node:assert/strict");
const { pathToFileURL } = require("node:url");
const root = process.argv[2];
async function check(api) {
  const doc = api.parseBytes("port=8080", api.Mode.CFX);
  try { assert.equal(doc.lookup("port").value, 8080n); }
  finally { doc.close(); }
}
(async () => {
  await check(require(root));
  await check(await import(pathToFileURL(root + "/src/index.mjs").href));
})().catch(error => { console.error(error); process.exitCode = 1; });
NODE

node editors/vscode/package.mjs --target "$target" --out "$work/cfx.vsix"
python3 - "$work/cfx.vsix" "$target" "$work/bundled-cfx" <<'PY'
import sys
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

archive, target, binary = sys.argv[1:]
with zipfile.ZipFile(archive) as package:
    manifest = ET.fromstring(package.read("extension.vsixmanifest"))
    identity = manifest.find(".//{*}Identity")
    if identity is None or identity.get("TargetPlatform") != target:
        raise SystemExit("Incorrect VSIX target")
    entry = package.getinfo("extension/bin/cfx")
    if not (entry.external_attr >> 16) & 0o111:
        raise SystemExit("Bundled CLI is not executable in the VSIX")
    Path(binary).write_bytes(package.read(entry))
Path(binary).chmod(0o755)
PY
[[ $(lipo -archs "$work/bundled-cfx") == "$arch" ]]
printf 'port=8080\n' | "$work/bundled-cfx" validate --mode cfx --json -
