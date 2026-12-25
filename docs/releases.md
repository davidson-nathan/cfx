# Download a release

CFX releases provide SDK archives, Python wheels, an npm package, VS Code
extensions, and checksums. Choose the archive and extension that match your
platform and processor architecture.

## SDK archives

| Platform | SDK archive | VS Code target |
| --- | --- | --- |
| Ubuntu Linux x64 | `cfx-ubuntu-x86_64.tar.gz` | `linux-x64` |
| Ubuntu Linux ARM64 | `cfx-ubuntu-arm64.tar.gz` | `linux-arm64` |
| Debian Linux x64 | `cfx-debian-x86_64.tar.gz` | `linux-x64` |
| Fedora Linux x64 | `cfx-fedora-x86_64.tar.gz` | `linux-x64` |
| macOS Intel x64 | `cfx-macos-x86_64.tar.gz` | `darwin-x64` |
| macOS Apple silicon ARM64 | `cfx-macos-arm64.tar.gz` | `darwin-arm64` |
| Windows x64 | `cfx-windows-x86_64.zip` | `win32-x64` |

VSIX filenames follow `cfx-VERSION-TARGET.vsix`, using the target in the
last column. SDK archives contain `bin/cfx` or `bin/cfx.exe` on Windows.

The Linux installer selects the matching archive or defaults to Ubuntu when
no match exists. Compatibility may vary.
Release downloads include `SHA256SUMS`. Verify the downloaded archive against
this file before extracting it. The installers do not verify release checksums
automatically.

For installation, see the [SDK guide](../README.md#native-sdk).

## Packages and extensions

Install Python wheels with `python -m pip install ./FILE.whl`, using the wheel
for your platform. Linux wheels are built on Ubuntu 24.04 and do not guarantee
compatibility with every Linux distribution.

Install the JavaScript package with `npm install @nathansan/cfx`.
Install CFX from the [Visual Studio Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
or run `code --install-extension nathansan.cfx`. To install a local VSIX,
run `code --install-extension ./FILE.vsix`.

For Go and Rust, see the guides for [Go](using-in-go.md) and
[Rust](using-in-rust.md) to add CFX to a project.
