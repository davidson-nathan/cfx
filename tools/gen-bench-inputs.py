#!/usr/bin/env python3
"""Generate deterministic benchmark inputs for the CFX API.

Usage:
    python3 tools/gen-bench-inputs.py DIR

DIR is created when it is missing. The script writes the workload files and
manifest.tsv into it. It reads no clock, randomness, or network, so two runs
into different directories produce byte-identical trees.

manifest.tsv has one header row and one row per workload with six
tab-separated columns:

    name    workload name, unique per row
    mode    cfx, conf, or ini
    file    input file name inside DIR
    limits  '-' for the implementation defaults, otherwise a comma-separated
            list of limit=value pairs (max-input-bytes, max-total-values)
    expect  'ok' or the expected error code (invalid-utf8, duplicate-key,
            resource-limit)
    ops     comma-separated operations: P (parse), L (parse-syntax),
            E (encode), D (edit)

Limit names map to Options.MaxTotalValues/MaxInputBytes (Go),
cfx_parse_options_set_limit (C), options.max_total_values/max_input_bytes
(C++), and max_total_values/max_input_bytes (Rust). Every harness in a row
applies the same explicit limits.
"""
import argparse
import re
import sys
from pathlib import Path

MANIFEST_NAME = "manifest.tsv"
MANIFEST_HEADER = ("name", "mode", "file", "limits", "expect", "ops")

# A valid CFX workload starts with this root assignment and never defines the
# key the edit operation inserts.
EDIT_PREFIX = "edit_scalar = 7"


def cfx_basic_escape(text, unicode_every=0):
    """Escape text for a CFX basic string, optionally turning some non-ASCII
    scalars into Unicode escapes."""
    out = []
    seen = 0
    for char in text:
        code = ord(char)
        if char == '"':
            out.append('\\"')
        elif char == "\\":
            out.append("\\\\")
        elif char == "\n":
            out.append("\\n")
        elif char == "\r":
            out.append("\\r")
        elif char == "\t":
            out.append("\\t")
        elif code < 0x20 or code == 0x7F:
            out.append(f"\\u{code:04x}")
        elif code > 0x7F:
            seen += 1
            if unicode_every and seen % unicode_every == 0:
                out.append(f"\\u{code:04X}" if code <= 0xFFFF else f"\\U{code:08X}")
            else:
                out.append(char)
        else:
            out.append(char)
    return "".join(out)


def cfx_multiline_escape(text):
    """Escape text for a CFX multiline body, keeping LF and tab raw."""
    out = []
    for char in text:
        code = ord(char)
        if char == '"':
            out.append('\\"')
        elif char == "\\":
            out.append("\\\\")
        elif char == "\n":
            out.append("\n")
        elif char == "\t":
            out.append("\t")
        elif code < 0x20 or code == 0x7F:
            out.append(f"\\u{code:04x}")
        else:
            out.append(char)
    return "".join(out)


def repeat_to_bytes(chunk, target):
    """Repeat chunk(index) until at least target UTF-8 bytes, then cut to it."""
    parts = []
    total = 0
    index = 0
    while total < target:
        piece = chunk(index)
        parts.append(piece)
        total += len(piece.encode("utf-8"))
        index += 1
    return b"".join(part.encode("utf-8") for part in parts)[:target].decode("utf-8", "ignore")


def build_small_cfx():
    title = "small-cfx " + "x" * 400
    multiline = "first line\n" + ("second line " + "y" * 200) + "\nthird line"
    lines = [
        EDIT_PREFIX,
        "# small CFX workload: every scalar kind",
        f'title = "{title}"',
        "enabled = true",
        "disabled = false",
        "nothing = null",
        "count = 42",
        "negative = -17",
        "ratio = 3.5",
        "exponent = 1.5e3",
        f'multiline = """{multiline}"""',
        "# section alpha",
        "[alpha]",
        'name = "alpha"',
        "size = 1",
        "weight = 0.25",
        "# section beta",
        "[beta]",
        'name = "beta"',
        "size = 2",
        "weight = 0.5",
    ]
    return "\n".join(lines) + "\n"


def build_wide_cfx():
    lines = [EDIT_PREFIX, "[wide]"]
    for index in range(10_000):
        lines.append(f'k{index:05d} = {index:d}')
    return "\n".join(lines) + "\n"


def build_nested_cfx():
    lines = [EDIT_PREFIX]
    for index in range(2_000):
        lines.append(f'n{index:04d}.a.b.c = {{ w = 1, x = 2, y = 3, z = 4 }}')
    return "\n".join(lines) + "\n"


def build_array_cfx():
    lines = [EDIT_PREFIX]
    for array_index in range(20):
        elements = ", ".join(str((array_index * 500 + i) % 100_000) for i in range(500))
        lines.append(f'a{array_index:02d} = [{elements!s}]')
    big = ", ".join(str(i) for i in range(5_000))
    lines.append(f"big = [{big}]")
    return "\n".join(lines) + "\n"


def build_aot_cfx():
    lines = [EDIT_PREFIX]
    for entry in range(1_000):
        lines.append("[[servers]]" if entry == 0 else "---")
        lines.append(f'name = "server-{entry:04d}"')
        lines.append(f'port = {8000 + entry:d}')
        lines.append(f'region = "region-{entry % 7:d}"')
        lines.append(f'weight = {entry % 11:d}')
    return "\n".join(lines) + "\n"


def build_strings_cfx():
    lines = [EDIT_PREFIX]
    for index in range(256):
        text = repeat_to_bytes(
            lambda n, index=index: (
                f'café λ日本 😀 abc {index:03d}-{n:03d} '
            ),
            1024,
        )
        lines.append(f's{index:03d} = "{cfx_basic_escape(text, unicode_every=13)!s}"')
    for index in range(4):
        text = repeat_to_bytes(
            lambda n, index=index: (
                f'line {n:04d} café 日本 😀 "q" \\ end\n'
            ),
            16 * 1024,
        )
        lines.append(f'm{index:d} = """{cfx_multiline_escape(text)!s}"""')
    return "\n".join(lines) + "\n"


def build_unicode_cfx():
    lines = [
        EDIT_PREFIX,
        "# commentaire: caf\u00e9 (2 octets), \u65e5\u672c (3 octets), \U0001F600 (4 octets)",
        '"\u00e9-key" = "valeur \u00e9"',
        '"\u65e5-key" = "valeur \u65e5"',
        '"\U0001F600-key" = "valeur \U0001F600"',
        '["s\u00e9ction-\u65e5"]',
        '"\u00e9" = "\u00e9\u00e9"',
        '"\u65e5" = "\u65e5\u65e5"',
        '"\U0001F600" = "\U0001F600\U0001F600"',
        "# fin du document",
    ]
    text = "\r\n".join(lines) + "\r\n"
    return b"\xef\xbb\xbf" + text.encode("utf-8")


def build_large_cfx():
    """Return (bytes, semantic value count) for the large CFX workload."""
    lines = [EDIT_PREFIX, "# large CFX benchmark workload"]
    values = 1  # edit_scalar
    for section in range(300):
        lines.append(f'[s{section:03d}]')
        values += 1  # the section table
        for key in range(200):
            lines.append(
                f'''k{key:03d} = "value-{section:03d}-{key:03d}-{'x' * 20!s}"'''
            )
            values += 1  # the scalar
    for entry in range(300):
        lines.append("[[servers]]" if entry == 0 else "---")
        if entry == 0:
            values += 1  # the array created by the first header
        values += 1  # the appended open table entry
        for field in range(4):
            lines.append(f'field{field:d} = {entry * 4 + field:d}')
            values += 1  # the scalar
    for array_index in range(100):
        elements = ", ".join(
            str((array_index * 200 + i) % 1000) for i in range(200)
        )
        lines.append(f'arr{array_index:03d} = [{elements!s}]')
        values += 1 + 200  # the array and its elements
    lines.append("# end of large workload")
    return ("\n".join(lines) + "\n").encode("utf-8"), values


def build_line_conf():
    lines = ["# CONF benchmark workload"]
    for section in range(64):
        lines.append(f'[section-{section:02d}]')
        lines.append(f'# section {section:02d}')
        for key in range(32):
            lines.append(f'key{key:02d} = value-{section:02d}-{key:02d}')
    return "\n".join(lines) + "\n"


def build_line_ini():
    lines = ["; INI benchmark workload"]
    for section in range(64):
        lines.append(f'[section-{section:02d}]')
        lines.append(f'; section {section:02d}')
        for key in range(32):
            value = f'value-{section:02d}-{key:02d}'
            if key % 8 == 7:
                lines.append(f'key{key:02d} = "{value!s} \\t"')
            else:
                lines.append(f'key{key:02d} = {value!s}')
    return "\n".join(lines) + "\n"


def make_invalid_utf8(data):
    """Replace one ASCII byte at or after 95% with an invalid UTF-8 byte."""
    buf = bytearray(data)
    index = int(len(buf) * 0.95)
    while index < len(buf) and (buf[index] >= 0x80 or buf[index] in b"\r\n"):
        index += 1
    if index >= len(buf):
        raise RuntimeError("no ASCII byte at or after the 95% mark")
    buf[index] = 0xFF
    return bytes(buf)


def make_duplicate_key(data):
    """Insert a duplicate assignment at the first assignment line after 95%."""
    lines = data.splitlines(keepends=True)
    target = int(len(data) * 0.95)
    offset = 0
    start = 0
    for index, line in enumerate(lines):
        if offset + len(line) > target:
            start = index
            break
        offset += len(line)
    pattern = re.compile(rb"^([A-Za-z0-9_.\-]+) = ")
    for index in range(start, len(lines)):
        match = pattern.match(lines[index])
        if match:
            lines.insert(index, match.group(1) + b" = 0\n")
            return b"".join(lines)
    raise RuntimeError("no assignment line at or after the 95% mark")


def generate():
    """Return (files, manifest bytes) for every workload."""
    files = {}
    rows = []

    def add(name, mode, file_name, data, limits="-", expect="ok", ops="P,L,E,D"):
        files[file_name] = data
        rows.append((name, mode, file_name, limits, expect, ops))

    add("small-cfx", "cfx", "small-cfx.cfx", build_small_cfx().encode("utf-8"))
    add("wide-cfx", "cfx", "wide-cfx.cfx", build_wide_cfx().encode("utf-8"))
    add("nested-cfx", "cfx", "nested-cfx.cfx", build_nested_cfx().encode("utf-8"))
    add("array-cfx", "cfx", "array-cfx.cfx", build_array_cfx().encode("utf-8"))
    add("aot-cfx", "cfx", "aot-cfx.cfx", build_aot_cfx().encode("utf-8"))
    add("strings-cfx", "cfx", "strings-cfx.cfx", build_strings_cfx().encode("utf-8"))
    add("unicode-cfx", "cfx", "unicode-cfx.cfx", build_unicode_cfx())
    large, value_count = build_large_cfx()
    add("large-cfx", "cfx", "large-cfx.cfx", large)
    add("line-conf", "conf", "line-conf.conf", build_line_conf().encode("utf-8"), ops="P,L,E")
    add("line-ini", "ini", "line-ini.ini", build_line_ini().encode("utf-8"), ops="P,L,E")

    def add_error(name, file_name, limits, expect, data=None):
        if data is not None:
            files[file_name] = data
        rows.append((name, "cfx", file_name, limits, expect, "P"))

    add_error("err-invalid-utf8", "err-invalid-utf8.cfx", "-", "invalid-utf8",
              make_invalid_utf8(large))
    add_error("err-duplicate-key", "err-duplicate-key.cfx", "-", "duplicate-key",
              make_duplicate_key(large))
    add_error("err-total-values", "large-cfx.cfx",
              f'max-total-values={value_count * 9 // 10:d}', "resource-limit")
    add_error("err-input-bytes", "large-cfx.cfx",
              f'max-input-bytes={len(large) - 1:d}', "resource-limit")

    manifest_lines = ["\t".join(MANIFEST_HEADER)]
    manifest_lines.extend("\t".join(row) for row in rows)
    manifest = ("\n".join(manifest_lines) + "\n").encode("utf-8")
    return files, manifest


def main(argv=None):
    parser = argparse.ArgumentParser(
        description="Generate the deterministic benchmark inputs and manifest."
    )
    parser.add_argument(
        "directory", type=Path, help="output directory, created when missing"
    )
    args = parser.parse_args(argv)
    directory = args.directory
    if directory.exists() and not directory.is_dir():
        parser.error(f"{directory} exists and is not a directory")
    try:
        directory.mkdir(parents=True, exist_ok=True)
    except OSError as error:
        print(f"error: cannot create {directory}: {error}", file=sys.stderr)
        return 1
    files, manifest = generate()
    try:
        for name in sorted(files):
            (directory / name).write_bytes(files[name])
        (directory / MANIFEST_NAME).write_bytes(manifest)
    except OSError as error:
        print(f"error: cannot write to {directory}: {error}", file=sys.stderr)
        return 1
    print(f'wrote {len(files):d} workloads and {MANIFEST_NAME!s} to {directory!s}')
    return 0


if __name__ == "__main__":
    sys.exit(main())
