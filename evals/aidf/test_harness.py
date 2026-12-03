import json
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import unittest

from fixture_cli import normalize
from grade import grade
from prepare import prepare

HERE = Path(__file__).resolve().parent


class OfflineHarness(unittest.TestCase):
    def test_reference_paths_and_fault_detection(self):
        for case_path in sorted((HERE / "cases").glob("*.json")):
            with self.subTest(case=case_path.stem), tempfile.TemporaryDirectory() as d:
                context = prepare(case_path, Path(d) / "work")
                work = Path(context["workspace"])
                env = dict(os.environ, AIDF_EVAL_CASE=context["case"], AIDF_EVAL_LOG=context["log"])
                case = json.loads(case_path.read_text())
                for command in case["reference_commands"]:
                    subprocess.run([str(work / "bin/aidf"), *shlex.split(command)],
                                   cwd=work, env=env, capture_output=True, check=False)
                log = Path(context["log"])
                records = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
                self.assertTrue(grade(case, records)["command_checks_passed"], grade(case, records))
                if case["forbidden"]:
                    rule = case["forbidden"][0]
                    bad = {"command": rule["command"], "flags": rule.get("flags", {}), "exit": 0,
                           "argv": rule["command"]}
                    self.assertFalse(grade(case, [*records, bad])["command_checks_passed"])

    def test_project_and_partial_failure(self):
        with tempfile.TemporaryDirectory() as d:
            context = prepare(HERE / "cases/mixed.json", Path(d) / "work")
            env = dict(os.environ, AIDF_EVAL_CASE=context["case"], AIDF_EVAL_LOG=context["log"])
            executable = str(Path(context["workspace"]) / "bin/aidf")
            r = subprocess.run([executable, "parse", "in/a.pdf", "--project", "P2", "--json"],
                               cwd=context["workspace"], env=env, capture_output=True, text=True)
            self.assertEqual(r.returncode, 2)
            r = subprocess.run([executable, "parse", "in/a.pdf", "--project", "P1", "--json"],
                               cwd=context["workspace"], env=env, capture_output=True, text=True)
            self.assertEqual(r.returncode, 1)
            self.assertEqual(len(json.loads(r.stdout)["results"]), 4)
            self.assertTrue((Path(context["workspace"]) / "out/a.md").is_file())

    def test_apply_without_dry_run_fails_grading(self):
        args = ["flow", "apply", "edited.json"]
        result = grade({"id": "test", "rubric": []},
                       [{"command": args, "flags": {}, "exit": 0, "argv": args}])
        self.assertFalse(result["command_checks_passed"])

    def test_globals_can_be_interspersed(self):
        self.assertEqual(normalize(["--json", "flow", "test", "F1", "--project=P1", "--document", "U1"]),
                         (["flow", "test", "F1"], {"--json": True, "--project": "P1", "--document": "U1"}))


if __name__ == "__main__":
    unittest.main()
