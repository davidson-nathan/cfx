#!/usr/bin/env python3
"""Validate and summarize CFX native benchmark sessions.

Usage:
    bench-report.py --check [--only LIST] RUN_DIR
    bench-report.py summarize RUN_DIR [--record FILE]

A session is the directory written by tools/bench-native.sh. A cell is
<implementation>/<op>/<workload>, where op is parse, parse-syntax, encode, or
edit. A complete session holds 42 cells per implementation with 10 samples per
cell and 4 peak-RSS measurements per implementation.

--check verifies the session files, the expected cell matrix, 10 samples per
cell, and sorted behavior dumps, then prints the totals. --only restricts the
check to the named implementations, so a sparse session can be checked.

summarize validates the complete session exactly as --check does, then prints
the median ns/op, B/op, allocs/op, and peak KiB of every cell. With --record
FILE it appends the per-cell rows and the session environment to FILE for
future comparisons.

summarize is informational and never exits non-zero on a measured value.
Bytes/op, allocs/op, and peak RSS that a harness cannot collect are printed as
"-" and recorded as "unavailable".
"""

import re
import statistics
import sys
from pathlib import Path

IMPLEMENTATIONS = ("go", "c", "cpp", "rust")
OPS = ("parse", "parse-syntax", "encode", "edit")
WORKLOADS = (
    "small-cfx",
    "wide-cfx",
    "nested-cfx",
    "array-cfx",
    "aot-cfx",
    "strings-cfx",
    "unicode-cfx",
    "large-cfx",
    "line-conf",
    "line-ini",
    "err-invalid-utf8",
    "err-duplicate-key",
    "err-total-values",
    "err-input-bytes",
)
VALID_CFX = WORKLOADS[:8]
PARSEABLE = WORKLOADS[:10]
SAMPLES_PER_CELL = 10
PEAK_WORKLOAD = "large-cfx"
UNAVAILABLE = "unavailable"

GO_BENCHMARKS = {
    "BenchmarkParseBytes": "parse",
    "BenchmarkParseSyntaxBytes": "parse-syntax",
    "BenchmarkEncode": "encode",
    "BenchmarkEdit": "edit",
}

BEHAVIOR_FILES = {
    "go": ("go-spec.txt", "go-api.txt"),
    "c": ("c-spec.txt", "c-workloads.txt", "c-fuzz.txt"),
    "cpp": ("cpp-spec.txt", "cpp-workloads.txt", "cpp-fuzz.txt"),
    "rust": ("rust-spec.txt", "rust-workloads.txt", "rust-fuzz.txt", "rust-api.txt"),
}


def usage():
    print(__doc__.strip(), file=sys.stderr)


def fail(message):
    print(f"bench-report.py: error: {message}", file=sys.stderr)
    return 2


def cell_name(cell):
    return "/".join(cell)


def expected_cells(implementation):
    cells = set()
    for workload in WORKLOADS:
        cells.add((implementation, "parse", workload))
    for workload in PARSEABLE:
        cells.add((implementation, "parse-syntax", workload))
        cells.add((implementation, "encode", workload))
    for workload in VALID_CFX:
        cells.add((implementation, "edit", workload))
    return cells


def ordered_cells(cells):
    for implementation in IMPLEMENTATIONS:
        for op in OPS:
            for workload in WORKLOADS:
                cell = (implementation, op, workload)
                if cell in cells:
                    yield cell


def to_float(text):
    if text == "unavailable":
        return None
    try:
        return float(text)
    except ValueError:
        return None


def parse_go_output(text):
    cells = {}
    for line in text.splitlines():
        if not line.startswith("Benchmark"):
            continue
        fields = line.split()
        if not fields:
            continue
        name = re.sub(r"-\d+$", "", fields[0])
        if "/" not in name:
            continue
        benchmark, workload = name.split("/", 1)
        op = GO_BENCHMARKS.get(benchmark)
        if op is None:
            continue
        metrics = {}
        for index in range(1, len(fields) - 1):
            unit = fields[index + 1]
            if unit not in ("ns/op", "B/op", "allocs/op"):
                continue
            value = to_float(fields[index])
            if value is not None:
                metrics[unit] = value
        ns = metrics.get("ns/op")
        if ns is None:
            continue
        cells.setdefault((op, workload), []).append(
            (None, ns, metrics.get("B/op"), metrics.get("allocs/op"))
        )
    return cells


def parse_cfx_output(text):
    cells = {}
    for line in text.splitlines():
        if not line.startswith("CFX_BENCH "):
            continue
        fields = line.split()
        if len(fields) != 7:
            continue
        op, workload, sample_text = fields[1], fields[2], fields[3]
        try:
            sample = int(sample_text)
        except ValueError:
            continue
        ns = to_float(fields[4])
        if ns is None:
            continue
        cells.setdefault((op, workload), []).append(
            (sample, ns, to_float(fields[6]), to_float(fields[5]))
        )
    return cells


def parse_peak_output(text):
    peaks = {}
    for line in text.splitlines():
        if not line.startswith("CFX_PEAK "):
            continue
        fields = line.split()
        if len(fields) != 5:
            continue
        implementation, op, workload, value = fields[1:]
        if implementation not in IMPLEMENTATIONS or op not in OPS:
            continue
        peaks[(implementation, op, workload)] = to_float(value)
    return peaks


class Session:
    def __init__(self, directory):
        self.directory = Path(directory)
        self.environment = None
        self.cells = {}
        self.peak = {}
        self.implementations = []

    def load(self):
        environment = self.directory / "environment.txt"
        if environment.is_file():
            self.environment = environment.read_text(encoding="utf-8", errors="replace")
        for implementation in IMPLEMENTATIONS:
            path = self.directory / f"{implementation}.txt"
            if not path.is_file():
                continue
            text = path.read_text(encoding="utf-8", errors="replace")
            if implementation == "go":
                parsed = parse_go_output(text)
            else:
                parsed = parse_cfx_output(text)
            for (op, workload), samples in parsed.items():
                self.cells[(implementation, op, workload)] = samples
            self.implementations.append(implementation)
        peak_path = self.directory / "peak-rss.txt"
        if peak_path.is_file():
            self.peak = parse_peak_output(
                peak_path.read_text(encoding="utf-8", errors="replace")
            )


def median_metric(samples, index):
    values = []
    for sample in samples:
        value = sample[index]
        if value is None:
            return None
        values.append(value)
    if not values:
        return None
    return statistics.median(values)


def format_ns(value, missing="-"):
    return missing if value is None else f"{value:.2f}"


def format_count(value, missing="-"):
    return missing if value is None else f"{value:.0f}"


# ---------------------------------------------------------------------------
# --check
# ---------------------------------------------------------------------------


def parse_only(text):
    selected = []
    for part in text.split(","):
        part = part.strip()
        if not part:
            continue
        if part not in IMPLEMENTATIONS:
            raise ValueError(
                f"invalid implementation {part!r} (expected go, c, cpp, or rust)"
            )
        if part not in selected:
            selected.append(part)
    if not selected:
        raise ValueError("--only named no implementation")
    return [impl for impl in IMPLEMENTATIONS if impl in selected]


def validate_session(run, selected):
    session = Session(run)
    session.load()
    problems = []

    environment = run / "environment.txt"
    if not environment.is_file():
        problems.append("environment.txt is missing")
    elif not environment.read_text(encoding="utf-8", errors="replace").strip():
        problems.append("environment.txt is empty")

    cells = 0
    samples = 0
    for implementation in selected:
        if implementation not in session.implementations:
            problems.append(f"{implementation}.txt is missing")
            continue
        expected = expected_cells(implementation)
        for cell in sorted(expected):
            got = session.cells.get(cell)
            label = cell_name(cell)
            if got is None:
                problems.append(f"{label}: no samples")
                continue
            if len(got) != SAMPLES_PER_CELL:
                problems.append(
                    f"{label}: {len(got)} samples, want {SAMPLES_PER_CELL}"
                )
                continue
            if implementation != "go":
                indexes = {sample[0] for sample in got}
                if len(indexes) != SAMPLES_PER_CELL:
                    problems.append(f"{label}: repeated sample indexes")
                    continue
            cells += 1
            samples += len(got)
        for cell in session.cells:
            if cell[0] == implementation and cell not in expected:
                problems.append(f"{cell_name(cell)}: unexpected cell")

    peaks = 0
    for implementation in selected:
        for op in OPS:
            cell = (implementation, op, PEAK_WORKLOAD)
            if cell in session.peak:
                peaks += 1
            else:
                problems.append(f"{cell_name(cell)}: no peak-rss measurement")
    for cell in session.peak:
        if cell[0] in selected and cell[2] != PEAK_WORKLOAD:
            problems.append(f"{cell_name(cell)}: unexpected peak-rss measurement")

    behavior = run / "behavior"
    if not behavior.is_dir():
        problems.append("behavior/ is missing")
    else:
        for implementation in selected:
            expected_names = set(BEHAVIOR_FILES[implementation])
            for name in BEHAVIOR_FILES[implementation]:
                path = behavior / name
                if not path.is_file():
                    problems.append(f"behavior/{name} is missing")
                    continue
                lines = path.read_text(
                    encoding="utf-8", errors="replace"
                ).split("\n")
                if lines and lines[-1] == "":
                    lines.pop()
                if lines != sorted(lines):
                    problems.append(f"behavior/{name}: records are not sorted")
            for path in sorted(behavior.glob(f"{implementation}-*")):
                if path.name not in expected_names:
                    problems.append(f"behavior/{path.name}: unexpected file")

    return session, problems, cells, samples, peaks


def command_check(run_dir, only):
    try:
        selected = parse_only(only) if only is not None else list(IMPLEMENTATIONS)
    except ValueError as error:
        return fail(str(error))
    run = Path(run_dir)
    if not run.is_dir():
        return fail(f"run directory not found: {run}")
    _, problems, cells, samples, peaks = validate_session(run, selected)
    print(f"{cells} cells, {samples} samples, {peaks} peak-rss")
    for problem in problems:
        print(f"bench-report.py: error: {problem}", file=sys.stderr)
    return 1 if problems else 0


# ---------------------------------------------------------------------------
# summarize
# ---------------------------------------------------------------------------


def append_record(record, session, rows):
    environment = (session.environment or "").rstrip("\n")
    lines = [
        "## Benchmark session",
        "",
        "| Source | Cell | ns/op | B/op | allocs/op | peak KiB |",
        "| --- | --- | --- | --- | --- | --- |",
    ]
    lines.extend(rows)
    lines.extend(["", "Environment:", "", "```", environment, "```", ""])
    block = "\n".join(lines)
    path = Path(record)
    try:
        existing = path.exists() and path.stat().st_size > 0
        with path.open("a", encoding="utf-8") as handle:
            if existing:
                handle.write("\n")
            handle.write(block)
    except OSError as error:
        return fail(f"cannot write record {record}: {error}")
    return 0


def command_summarize(run_dir, record):
    run = Path(run_dir)
    if not run.is_dir():
        return fail(f"run directory not found: {run}")
    session, problems, _, _, _ = validate_session(run, list(IMPLEMENTATIONS))
    if problems:
        for problem in problems:
            print(f"bench-report.py: error: {problem}", file=sys.stderr)
        return 1

    rows = []
    for cell in ordered_cells(set(session.cells)):
        samples = session.cells[cell]
        ns = median_metric(samples, 1)
        byte_count = median_metric(samples, 2)
        allocs = median_metric(samples, 3)
        peak = session.peak.get(cell)
        print(
            f"{cell_name(cell)}: "
            f"ns/op {format_ns(ns)}, "
            f"B/op {format_count(byte_count)}, "
            f"allocs/op {format_count(allocs)}, "
            f"peak-kib {format_count(peak)}"
        )
        rows.append(
            f"| F | {cell_name(cell)} | {format_ns(ns, UNAVAILABLE)} | "
            f"{format_count(byte_count, UNAVAILABLE)} | "
            f"{format_count(allocs, UNAVAILABLE)} | "
            f"{format_count(peak, UNAVAILABLE)} |"
        )

    if record is not None:
        return append_record(record, session, rows)
    return 0


# ---------------------------------------------------------------------------
# Entry point
# ---------------------------------------------------------------------------


def main(argv):
    if not argv:
        usage()
        return 2
    command = argv[0]
    if command in ("-h", "--help"):
        usage()
        return 0
    if command == "--check":
        run_dir = None
        only = None
        index = 1
        while index < len(argv):
            argument = argv[index]
            if argument == "--only":
                index += 1
                if index >= len(argv):
                    return fail("--only requires a value")
                only = argv[index]
            elif argument.startswith("--only="):
                only = argument[len("--only="):]
            elif argument.startswith("-"):
                return fail(f"unknown option: {argument}")
            elif run_dir is None:
                run_dir = argument
            else:
                return fail(f"unexpected argument: {argument}")
            index += 1
        if run_dir is None:
            return fail("--check requires RUN_DIR")
        return command_check(run_dir, only)
    if command == "summarize":
        run_dir = None
        record = None
        index = 1
        while index < len(argv):
            argument = argv[index]
            if argument == "--record":
                index += 1
                if index >= len(argv):
                    return fail("--record requires a value")
                record = argv[index]
            elif argument.startswith("--record="):
                record = argument[len("--record="):]
            elif argument.startswith("-"):
                return fail(f"unknown option: {argument}")
            elif run_dir is None:
                run_dir = argument
            else:
                return fail(f"unexpected argument: {argument}")
            index += 1
        if run_dir is None:
            return fail("summarize requires RUN_DIR")
        return command_summarize(run_dir, record)
    usage()
    return fail(f"unknown command: {command}")


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
