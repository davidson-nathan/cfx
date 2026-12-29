#!/usr/bin/env python3
"""Run native test commands with logs and summarize their results."""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
LABELS = {
    "c": "C", "cpp": "C++", "go": "Go", "rust": "Rust", "cfx": "cfx",
    "cross-language": "Cross-language", "python": "Python",
    "javascript": "JavaScript", "vscode": "VS Code",
}
LOCAL_SUITES = (
    ("c", "test-c"), ("cpp", "test-cpp"), ("go", "test-go"),
    ("rust", "test-rust"), ("cfx", "test-cfx"),
    ("cross-language", "cross-test"),
)


def write_json(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def label(name):
    return LABELS.get(name, name)


def status_line(result):
    skipped = result.get("skipped", [])
    suffix = f"  (skipped: {', '.join(skipped)})" if skipped else ""
    return f" {label(result['name']):<16} {result['status']:<5} {result['seconds']:>7.1f}s{suffix}"


def run_suite(name, directory, command, verbose=False, env=None):
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]*", name) or not command:
        raise ValueError("A simple suite name and command are required")
    directory.mkdir(parents=True, exist_ok=True)
    log = directory / f"{name}.log"
    start = time.monotonic()
    rc = 1
    with log.open("w", encoding="utf-8") as output:
        try:
            if os.name == "nt":
                command = [shutil.which(command[0]) or command[0], *command[1:]]
            with subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                  text=True, encoding="utf-8", errors="replace", env=env) as process:
                for line in process.stdout:
                    output.write(line)
                    if verbose:
                        print(line, end="", flush=True)
                rc = process.wait()
        except OSError as exc:
            output.write(f"Could not execute {command[0]}: {exc}\n")
            if verbose:
                print(f"Could not execute {command[0]}: {exc}", flush=True)
    # CTest reports skipped tests in its per-test result lines.
    skipped = []
    if name in ("c", "cpp"):
        for line in log.read_text(encoding="utf-8").splitlines():
            match = re.search(r"Test\s+#\d+:\s+(\S+).*\*\*\*Skipped", line)
            if match:
                skipped.append(match.group(1))
    result = {
        "name": name, "status": "PASS" if rc == 0 else "FAIL",
        "seconds": round(time.monotonic() - start, 3), "exit_code": rc,
        "log": log.name, "skipped": skipped,
    }
    write_json(directory / f"{name}.json", result)
    print(status_line(result), flush=True)
    if rc and not verbose:
        lines = log.read_text(encoding="utf-8").splitlines()
        print(f"  Failure log: {log}", flush=True)
        if len(lines) > 80:
            print("  Showing the last 80 lines.", flush=True)
        print("\n".join(lines[-80:]), flush=True)
    return result


def cross_info(path):
    data = read_json(path)
    if (not isinstance(data, dict) or data.get("status") not in ("passed", "failed")
            or not isinstance(data.get("targets_requested"), list)
            or not data["targets_requested"] or not isinstance(data.get("implementations"), dict)
            or not isinstance(data.get("fixture_case_count"), int)
            or data["fixture_case_count"] <= 0):
        raise ValueError("invalid cross-language report")
    if data["status"] == "passed":
        for name in data["targets_requested"]:
            info = data["implementations"].get(name, {})
            if info.get("status") != "passed":
                raise ValueError("inconsistent cross-language report")
    return data


def cross_lines(data):
    lines = ["Cross-language fixtures"]
    for name in data.get("targets_requested", []):
        info = data.get("implementations", {}).get(name, {})
        lines.append(f" {label(name):<16} {info.get('status', 'missing').upper()}")
    lines.append(f" Fixtures       {data.get('fixture_case_count', 'unknown')} cases")
    lines.append(f" Versioning     {data.get('versioning', {}).get('status', 'unknown').upper()}")
    lines.append(f" Result         {data['status'].upper()}")
    return lines


def summarize(directory, names=None, cross_report=None, github=False, report_error=None):
    if names is None:
        names = sorted(p.stem for p in directory.glob("*.json") if p.name != "results.json")
    results = [read_json(directory / f"{name}.json") for name in names
               if (directory / f"{name}.json").exists()]
    cross = None
    error = report_error
    if cross_report:
        try:
            cross = cross_info(cross_report)
        except (OSError, ValueError) as exc:
            error = f"Cross-language report unavailable: {exc}"
    failed = not results or any(r["status"] != "PASS" for r in results) or bool(error)
    if cross and cross["status"] != "passed":
        failed = True
    if names and len(results) != len(names):
        failed = True
    payload = {"schema_version": 1, "status": "FAIL" if failed else "PASS",
               "suites": results}
    if cross:
        payload["cross_language"] = {
            k: cross.get(k) for k in ("status", "fixture_case_count", "targets_requested", "versioning")
        }
    if error:
        payload["report_error"] = error
    write_json(directory / "results.json", payload)
    md = ["## CFX test results", "", "| Suite | Status | Seconds | Skipped |",
          "|---|---|---:|---:|"]
    for r in results:
        md.append(f"| {label(r['name'])} | {r['status']} | {r['seconds']:.1f} | {len(r.get('skipped', []))} |")
    if names:
        for name in names:
            if not any(r["name"] == name for r in results):
                md.append(f"| {label(name)} | NOT RUN | — | — |")
    if cross:
        md.extend(["", (f"Shared fixtures: {cross.get('fixture_case_count', 'unknown')} cases. "
                   f"Versioning: {cross.get('versioning', {}).get('status', 'unknown')}."),
                   "", "| Target | Status |", "|---|---|"])
        for name in cross.get("targets_requested", []):
            info = cross.get("implementations", {}).get(name, {})
            status = info.get("status", "missing")
            md.append(f"| {label(name)} | {status.upper()} |")
        for name in cross.get("targets_requested", []):
            skips = cross.get("implementations", {}).get(name, {}).get("native_skipped", [])
            if skips:
                md.extend(["", f"Cross-language {label(name)} skipped: " + ", ".join(skips)])
    if error:
        md.extend(["", error])
    for r in results:
        if r.get("skipped"):
            md.extend(["", f"{label(r['name'])} skipped: " + ", ".join(r["skipped"])])
    md.extend(["", f"**Result: {payload['status']}**", ""])
    directory.mkdir(parents=True, exist_ok=True)
    (directory / "summary.md").write_text("\n".join(md), encoding="utf-8")
    if github:
        destination = os.environ.get("GITHUB_STEP_SUMMARY")
        if destination:
            with open(destination, "a", encoding="utf-8") as output:
                output.write("\n".join(md) + "\n")
    return payload


def local(args):
    directory = args.directory
    directory.mkdir(parents=True, exist_ok=True)
    for name, _ in LOCAL_SUITES:
        (directory / f"{name}.json").unlink(missing_ok=True)
    cross_report = args.build_dir / "tests" / "cross-language" / "report.json"
    previous = cross_report.stat().st_mtime_ns if cross_report.exists() else None
    print("CFX Test Suite", flush=True)
    env = os.environ.copy()
    for key in ("MAKEFLAGS", "MFLAGS", "MAKELEVEL"):
        env.pop(key, None)
    # Preserve make command-line configuration in the child invocations.
    for name, target in LOCAL_SUITES:
        command = [args.make, "--no-print-directory", target,
                   f"BUILD_DIR={args.build_dir}", f"CMAKE_CONFIG={args.config}",
                   f"VERBOSE={int(args.verbose)}"]
        run_suite(name, directory, command, args.verbose, env)
    fresh = cross_report.exists() and cross_report.stat().st_mtime_ns != previous
    payload = summarize(directory, [name for name, _ in LOCAL_SUITES],
                        cross_report if fresh else None,
                        report_error=None if fresh else "Cross-language report not produced in this run.")
    if not fresh:
        print(" Cross-language report not produced in this run.")
    elif payload.get("cross_language"):
        info = payload["cross_language"]
        print(f" Fixtures         {info['fixture_case_count']} cases across {len(info['targets_requested'] or [])} targets")
    print(f" Result           {payload['status']}\n Logs             {directory}", flush=True)
    return int(payload["status"] != "PASS")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    run = sub.add_parser("run")
    run.add_argument("--name", required=True)
    run.add_argument("--directory", type=Path, required=True)
    run.add_argument("--verbose", action="store_true")
    run.add_argument("command", nargs=argparse.REMAINDER)
    loc = sub.add_parser("local")
    loc.add_argument("--directory", type=Path, required=True)
    loc.add_argument("--build-dir", type=Path, required=True)
    loc.add_argument("--make", default="make")
    loc.add_argument("--config", default="Release")
    loc.add_argument("--verbose", action="store_true")
    summ = sub.add_parser("summary")
    summ.add_argument("--directory", type=Path, required=True)
    summ.add_argument("--cross-report", type=Path)
    summ.add_argument("--github", action="store_true")
    summ.add_argument("--expect", nargs="+")
    cross = sub.add_parser("cross-summary")
    cross.add_argument("--report", type=Path, required=True)
    args = parser.parse_args()
    if args.action == "run":
        command = args.command[1:] if args.command[:1] == ["--"] else args.command
        return int(run_suite(args.name, args.directory, command, args.verbose)["status"] != "PASS")
    if args.action == "local":
        return local(args)
    if args.action == "summary":
        return int(summarize(args.directory, names=args.expect, cross_report=args.cross_report,
                             github=args.github)["status"] != "PASS")
    try:
        data = cross_info(args.report)
    except (OSError, ValueError) as exc:
        print(f"Cannot read cross-language report: {exc}", file=sys.stderr)
        return 1
    print("\n".join(cross_lines(data)))
    return int(data["status"] != "passed")


if __name__ == "__main__":
    sys.exit(main())
