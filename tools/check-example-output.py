#!/usr/bin/env python3
"""Run a command and compare its stdout with a checked-in example fixture."""

import argparse
import difflib
import os
import subprocess
import sys
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", type=Path)
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    if not args.command:
        parser.error("a command is required")
    try:
        expected = args.fixture.read_bytes()
        result = subprocess.run(args.command, stdout=subprocess.PIPE, check=False)
    except OSError as error:
        print(error, file=sys.stderr)
        return 1
    if result.returncode:
        sys.stderr.buffer.write(result.stdout)
        print(f"Example exited with status {result.returncode}", file=sys.stderr)
        return 1
    actual = result.stdout
    # Native programs may emit CRLF on Windows.
    if os.name == "nt":
        actual = actual.replace(b"\r\n", b"\n")
    if actual != expected:
        print(f"Output differs from {args.fixture}", file=sys.stderr)
        sys.stderr.writelines(
            difflib.unified_diff(
                expected.decode("utf-8", "backslashreplace").splitlines(keepends=True),
                actual.decode("utf-8", "backslashreplace").splitlines(keepends=True),
                fromfile=str(args.fixture),
                tofile="actual stdout",
            )
        )
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
