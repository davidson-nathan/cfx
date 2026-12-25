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

Download files from [GitHub Releases](https://github.com/nathansandev/cfx/releases).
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

Install the JavaScript package with `npm install @nathansan/cfx`. Install the
VS Code extension from the [Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
or download the matching VSIX and run `code --install-extension ./FILE.vsix`.

The release workflow checks VSIX resources and runs the bundled validator on
each matching platform. The extension-host smoke test can be run separately
with `npm run test:host -- --vsix /absolute/path/to/FILE.vsix` from
`editors/vscode`. Installer and desktop integration testing requires the
corresponding operating system.

For Go and Rust, see the guides for [Go](using-in-go.md) and
[Rust](using-in-rust.md) to add CFX to a project.

## Maintainer release process

1. Prepare and review the versioned section in root `CHANGELOG.md` and the
   release notes. Commit the changelog as `chore(release): vX.Y.Z`.
2. Run the release checks and merge or push the preparation commit to
   `main` according to the repository's branch protections. The release
   workflow requires the tagged commit to be reachable from `main`.
3. Create a signed annotated `vX.Y.Z` tag on the verified remote commit.
   Put the reviewed Markdown notes in the tag message body, after a title
   and blank line. For example, run

   ```sh
   git tag --sign --cleanup=verbatim --file /path/to/notes.txt vX.Y.Z COMMIT
   ```

   Replace `COMMIT` with the reviewed commit SHA.
   Omit the Downloads section from the tag because the workflow adds it.
4. Push only the new tag. The Release workflow tests and packages the
   project, then waits for the `release-approval` environment before
   creating the GitHub Release. Authorized reviewers must approve the
   deployment. The npm and VS Code Marketplace jobs follow publication and
   use their respective environments.

The workflow reads the tag message body as Markdown. A lightweight tag or an
empty body uses GitHub-generated notes instead. Manual workflow dispatch
runs a preview and does not publish. Check the Release workflow and both
registry jobs for completion, then verify the release assets against
`SHA256SUMS`. Registry publication can fail after the GitHub Release exists.
