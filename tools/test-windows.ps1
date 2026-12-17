param(
    [Parameter(Mandatory = $true)]
    [ValidateSet("c", "cpp", "python", "javascript")]
    [string]$Suite
)

$ErrorActionPreference = "Stop"
$PSNativeCommandUseErrorActionPreference = $true

switch ($Suite) {
    "c" {
        cmake -S c -B build/c -DBUILD_TESTING=ON
        cmake --build build/c --config Release
        ctest --test-dir build/c -C Release --output-on-failure
    }
    "cpp" {
        cmake -S cpp -B build/cpp -DCFX_BUILD_TESTS=ON
        cmake --build build/cpp --config Release
        ctest --test-dir build/cpp -C Release --output-on-failure
    }
    "python" {
        cmake -S c -B build/python/native -DBUILD_TESTING=OFF -DBUILD_SHARED_LIBS=ON -DCMAKE_BUILD_TYPE=Release
        cmake --build build/python/native --config Release
        $env:CFX_LIB_PATH = "$PWD/build/python/native/Release/cfx.dll"
        $env:PYTHONPATH = "$PWD/bindings/python/src"
        python -m unittest discover -s bindings/python/tests -p 'test_*.py'
        python bindings/python/tests/test_spec.py
    }
    "javascript" {
        $headers = Join-Path $env:RUNNER_TEMP "node-headers"
        $version = node -p "process.versions.node"
        $gyp = Join-Path (Split-Path (Get-Command node).Source) "node_modules/npm/node_modules/node-gyp/bin/node-gyp.js"
        node $gyp install --devdir=$headers --target=$version
        $env:CFX_NODE_INCLUDE_DIR = "$headers/$version/include/node"
        node bindings/javascript/scripts/build-native.mjs --build-dir build/javascript/native
        $env:CFX_NODE_ADDON_PATH = "$PWD/build/javascript/native/Release/cfx_napi.node"
        npm --prefix bindings/javascript test
        npm --prefix bindings/javascript run test:spec
        npm --prefix bindings/javascript run typecheck
    }
}
