"""Exercise release decisions without contacting GitHub."""

import importlib.util
import unittest
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("gate", Path(__file__).with_name("check-release-ci.py"))
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)


class ReleaseCI(unittest.TestCase):
    def setUp(self):
        self.run_data = {
            "id": 42, "head_sha": "abc", "event": "push", "head_branch": "main",
            "status": "completed", "conclusion": "success",
        }
        self.run_data["html_url"] = "https://example.org/ci/42"
        tag = patch.dict(gate.os.environ, RELEASE_TAG="v1.2.3")
        tag.start()
        self.addCleanup(tag.stop)
        candidate = patch.object(gate, "candidate_tag", return_value="v1.2.3")
        candidate.start()
        self.addCleanup(candidate.stop)
        self.jobs = [{"name": name, "conclusion": "success"} for name in gate.REQUIRED]
        self.responses = [{"workflow_runs": [self.run_data]}, {"jobs": self.jobs}]
        self.api = patch.object(gate, "api", side_effect=lambda _: self.responses.pop(0))
        self.api.start()
        self.addCleanup(self.api.stop)
        sleep = patch.object(gate.time, "sleep")
        sleep.start()
        self.addCleanup(sleep.stop)

    def test_missing(self):
        self.responses = [{"workflow_runs": []}] * 4
        with self.assertRaisesRegex(SystemExit, "No main push"):
            gate.select("abc")

    def test_incomplete_matrix(self):
        for job in self.jobs:
            if job["name"] == "Platform Tests · macOS ARM64":
                job["conclusion"] = "skipped"
        with self.assertRaisesRegex(SystemExit, "macOS ARM64"):
            gate.select("abc")

    def test_failure(self):
        self.run_data["conclusion"] = "failure"
        with self.assertRaisesRegex(SystemExit, "failure"):
            gate.select("abc")

    def test_wrong_commit(self):
        with self.assertRaisesRegex(SystemExit, "identity"):
            gate.select("other")

    def test_cancelled(self):
        self.run_data["conclusion"] = "cancelled"
        with self.assertRaisesRegex(SystemExit, "cancelled"):
            gate.select("abc")

    def test_timeout(self):
        self.run_data["status"] = "queued"
        clock = patch.object(gate.time, "monotonic", side_effect=[0, 10800])
        with clock, self.assertRaisesRegex(SystemExit, "pending"):
            gate.select("abc")

    def test_wait_for_success(self):
        self.responses[0] = {"workflow_runs": [dict(self.run_data, status="in_progress")]}
        self.responses.insert(1, self.run_data)
        self.prepare_success()
        self.assertEqual(gate.select("abc"), (42, True))

    def prepare_success(self):
        runners = ["ubuntu-24.04", "ubuntu-24.04-arm", "macos-26-intel", "macos-26", "windows-2022"]
        self.responses.append({"artifacts": [
            {"name": "native-v1.2.3-" + runner, "expired": False} for runner in runners
        ]})

    def test_different_version_requires_fresh_build(self):
        self.prepare_success()
        with patch.dict(gate.os.environ, RELEASE_TAG="v1.2.4"):
            self.assertEqual(gate.select("abc"), (42, False))

    def test_expired_artifact(self):
        self.prepare_success()
        self.responses[-1]["artifacts"][0]["expired"] = True
        with self.assertRaisesRegex(SystemExit, "expired"):
            gate.select("abc")


if __name__ == "__main__":
    unittest.main()
