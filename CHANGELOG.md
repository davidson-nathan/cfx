# Changelog

Release notes for CFX are listed in reverse chronological order.

## [0.1.0] — 2026-12-10

### Added

- Add independent C17, C++20, Go, and Rust implementations for CONF, INI, and CFX parsing and serialization.
- Support typed CFX values, dotted paths, inline tables, arrays of tables, and type assertions alongside the string-based CONF and INI formats.
- Add source-preserving editing for assignments, sections, arrays, and type assertions, with canonical serialization for normalized output.
- Add a versioned C ABI with opaque handles, configurable allocation and resource limits, value lookup, builders, and revision-checked syntax edits.
- Add shared language specifications, conformance fixtures, and cross-language verification.
- Add native SDK packaging, CMake integration, and platform installers for the C and C++ libraries.
