"""Tests for the shared test reporter. Run with python -m unittest discover -s tools -p test_report.py."""
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("test_reporter", Path(__file__).with_name("test-report.py"))
reporter = importlib.util.module_from_spec(spec)
spec.loader.exec_module(reporter)


class ReporterTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="cfx test ")
        self.addCleanup(self.temp.cleanup)
        self.directory = Path(self.temp.name)

    def run_command(self, name, code, verbose=False):
        with contextlib.redirect_stdout(io.StringIO()) as stdout:
            result = reporter.run_suite(name, self.directory, [sys.executable, "-c", code], verbose)
        return result, stdout.getvalue()

    def test_pass_failure_and_verbose_logs(self):
        result, output = self.run_command("go", "print('hidden success')")
        self.assertEqual(result["status"], "PASS")
        self.assertNotIn("hidden success", output)
        self.assertIn("hidden success", (self.directory / "go.log").read_text())
        result, output = self.run_command("rust", "print('failure details'); raise SystemExit(7)")
        self.assertEqual(result["exit_code"], 7)
        self.assertIn("failure details", output)
        result, output = self.run_command("cpp", "print('Test #2: locale ...***Skipped')", True)
        self.assertEqual(result["skipped"], ["locale"])
        self.assertIn("***Skipped", output)

    def test_missing_command_is_failure(self):
        with contextlib.redirect_stdout(io.StringIO()):
            result = reporter.run_suite("c", self.directory, [str(self.directory / "missing-program")])
        self.assertEqual(result["status"], "FAIL")
        self.assertIn("Could not execute", (self.directory / "c.log").read_text())

    def test_summary_and_github_failure(self):
        self.run_command("c", "print('ok')")
        with patch.dict(os.environ, {"GITHUB_STEP_SUMMARY": str(self.directory / "github.md")}):
            summary = reporter.summarize(self.directory, ["c", "rust"], github=True)
        self.assertEqual(summary["status"], "FAIL")
        self.assertIn("NOT RUN", (self.directory / "github.md").read_text())
        self.assertEqual(json.loads((self.directory / "results.json").read_text())["status"], "FAIL")

    def test_cross_report_missing_invalid_and_failed(self):
        self.run_command("cross-language", "print('ok')")
        path = self.directory / "cross.json"
        self.assertEqual(reporter.summarize(self.directory, ["cross-language"], path)["status"], "FAIL")
        path.write_text('{"status": "passed"}')
        self.assertEqual(reporter.summarize(self.directory, ["cross-language"], path)["status"], "FAIL")
        data = {"status": "passed", "fixture_case_count": 1, "targets_requested": ["c"],
                "implementations": {"c": {"status": "failed"}}, "versioning": {"status": "passed"}}
        path.write_text(json.dumps(data))
        self.assertEqual(reporter.summarize(self.directory, ["cross-language"], path)["status"], "FAIL")
        data["implementations"]["c"]["status"] = "passed"
        path.write_text(json.dumps(data))
        self.assertEqual(reporter.summarize(self.directory, ["cross-language"], path)["status"], "PASS")

    def test_local_runs_all_suites_and_rejects_stale_report(self):
        build = self.directory / "build"
        cross = build / "tests" / "cross-language" / "report.json"
        cross.parent.mkdir(parents=True)
        cross.write_text(json.dumps({
            "status": "passed", "fixture_case_count": 1, "targets_requested": ["c"],
            "implementations": {"c": {"status": "passed"}},
        }))
        logs = build / "tests" / "logs"
        called = []

        def fake_run(name, directory, command, verbose, env):
            called.append(name)
            reporter.write_json(directory / f"{name}.json", {
                "name": name, "status": "FAIL" if name == "c" else "PASS",
                "seconds": 0.1, "skipped": [],
            })

        args = SimpleNamespace(directory=logs, build_dir=build, make="make",
                               config="Release", verbose=False)
        with patch.object(reporter, "run_suite", side_effect=fake_run):
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(reporter.local(args), 1)
        self.assertEqual(called, [name for name, _ in reporter.LOCAL_SUITES])
        result = reporter.read_json(logs / "results.json")
        self.assertIn("report_error", result)
        self.assertNotIn("cross_language", result)


if __name__ == "__main__":
    unittest.main()
