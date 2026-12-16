# Download a release

CFX releases provide SDK archives, Python wheels, an npm package, VS Code
extensions, and checksums. Choose the archive and extension that match your
platform and processor architecture.

| Platform | SDK archive | VS Code extension |
| --- | --- | --- |
| Ubuntu Linux x64 | `cfx-ubuntu-x86_64.tar.gz` | `linux-x64.vsix` |
| Ubuntu Linux ARM64 | `cfx-ubuntu-arm64.tar.gz` | `linux-arm64.vsix` |
| Debian Linux x64 | `cfx-debian-x86_64.tar.gz` | `linux-x64.vsix` |
| Fedora Linux x64 | `cfx-fedora-x86_64.tar.gz` | `linux-x64.vsix` |
| macOS Intel x64 | `cfx-macos-x86_64.tar.gz` | `darwin-x64.vsix` |
| macOS Apple silicon ARM64 | `cfx-macos-arm64.tar.gz` | `darwin-arm64.vsix` |
| Windows x64 | `cfx-windows-x86_64.zip` | `win32-x64.vsix` |

Download files from [GitHub Releases](https://github.com/nathansandev/cfx/releases).
The Linux installer selects the matching archive or defaults to Ubuntu when
no match exists. Compatibility may vary.

For installation, see the [SDK guide](../README.md#install).

Install Python wheels with `python -m pip install ./FILE.whl`, using the wheel
for your platform. Linux wheels are built on Ubuntu 24.04 and do not guarantee
compatibility with every Linux distribution.

Install the JavaScript package with `npm install @nathansan/cfx`. Install the
VS Code extension from the [Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
or download the matching VSIX and run `code --install-extension ./FILE.vsix`.

For Go and Rust, see the guides for [Go](using-in-go.md) and
[Rust](using-in-rust.md) to add CFX to a project.
