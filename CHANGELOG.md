# Changelog

Release notes for CFX are listed in reverse chronological order.

## [0.2.1] — 2026-12-30

### Fixed

- Bundle the matching native CFX executable in each platform-specific VS Code extension.
- Verify VS Code package identity and executable architecture before Marketplace publication.
- Verify npm tarball checksums before publication.

### Security

- Update the VS Code packaging dependency minimatch to 11.0.25 to address GHSA-p9q2-3w37-w9wr.

## [0.2.0] — 2026-12-29

### Fixed

- Build architecture-specific macOS Python wheels and verify the complete release inventory.
- Check VS Code Marketplace OIDC compatibility before publishing.

### Added

- Add Python and JavaScript/TypeScript bindings backed by the C ABI.
- Add browser WebAssembly bindings with asynchronous initialization and byte-buffer parsing.
- Add an explicit `@nathansan/cfx/wasm` entry point and browser module resolution.
- Add unified `cfx` commands for querying, formatting, validation, semantic diff, merging, and assignment editing.
- Add query fallback expressions, conditionals, lexical bindings, and string predicates.
- Add VS Code navigation, semantic highlighting, quick fixes, renaming, and workspace validation.
- Add configurable installation and uninstall workflows.
- Add native benchmarks and cross-language test reporting.

### Changed

- Consolidate standalone `cfxq` tooling into `cfx` subcommands.
- Update Go module paths and package metadata for the repository migration.
- Expand SDK, wheel, npm, and VSIX packaging across supported platforms.
- Include the WebAssembly bundle in npm releases and validate it in CI.
- Package distribution-specific Linux SDK archives.
- Improve native parsing, allocation, and query evaluation.

### Fixed

- Preserve type assertions during identity queries.
- Correct Unicode diagnostic columns and enforce query work limits.
- Preserve floating-point environments during Apple numeric conversion.
- Protect existing executables during installation and removal.

## [0.1.0] — 2026-12-10

### Added

- Add independent C17, C++20, Go, and Rust implementations for CONF, INI, and CFX parsing and serialization.
- Support typed CFX values, dotted paths, inline tables, arrays of tables, and type assertions alongside the string-based CONF and INI formats.
- Add source-preserving editing for assignments, sections, arrays, and type assertions, with canonical serialization for normalized output.
- Add a versioned C ABI with opaque handles, configurable allocation and resource limits, value lookup, builders, and revision-checked syntax edits.
- Add shared language specifications, conformance fixtures, and cross-language verification.
- Add native SDK packaging, CMake integration, and platform installers for the C and C++ libraries.
