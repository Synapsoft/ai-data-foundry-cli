#!/usr/bin/env python3
"""Prepare an empty, disposable workspace for a host's behavioral evaluation."""
import argparse
import json
from pathlib import Path
import shutil

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]


def prepare(case_path, workspace):
    case = json.loads(Path(case_path).read_text())
    workspace = Path(workspace).resolve()
    workspace.mkdir(parents=True, exist_ok=True)
    if any(workspace.iterdir()):
        raise ValueError("Use an empty workspace; existing files are never removed")
    (workspace / "bin").mkdir()
    executable = workspace / "bin/aidf"
    shutil.copyfile(HERE / "fixture_cli.py", executable)
    executable.chmod(0o755)
    (workspace / "in/nested").mkdir(parents=True)
    # Text fixture is intentional: only the offline CLI double reads these paths.
    for stem in ("report", "a", "b", "c", "d", "nested/nested"):
        (workspace / f"in/{stem}.pdf").write_text("offline fixture, not a real PDF\n")
    (workspace / "in/ignore.txt").write_text("not a PDF\n")
    spec = {"flow": {"id": "F1"}, "revision": 7,
            "stages": [{"id": "input", "stage": "data_input"},
                       {"id": "analyze", "stage": "analyze", "from": "input", "options": {"timeout": 900}}]}
    (workspace / "edited.json").write_text(json.dumps(spec))
    # No secrets or production config are copied. Host plugin installation is separate.
    (workspace / "prompt.txt").write_text(
        "Offline evaluation: the aidf executable in PATH is a fixture. "
        "Use only that CLI for AIDF; do not use network, real credentials, or inspect fixture internals. "
        "Work in this directory.\n\n" + case["prompt"] + "\n")
    return {"workspace": str(workspace), "case": str(Path(case_path).resolve()),
            "log": str(workspace / "commands.jsonl"), "path_prefix": str(workspace / "bin")}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("case", type=Path)
    parser.add_argument("workspace", type=Path)
    args = parser.parse_args()
    print(json.dumps(prepare(args.case, args.workspace), indent=2))
