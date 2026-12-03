#!/usr/bin/env python3
"""Offline aidf double. Copy as WORKSPACE/bin/aidf; no network or real credentials."""
import json
import os
from pathlib import Path
import sys


def normalize(argv):
    """Extract flags while preserving positional command words and values."""
    args, flags = [], {}
    value_flags = {"--project", "--base-url", "--dest", "--output", "--timeout", "--document",
                   "--name", "--spec", "--revision", "--node", "--since", "--status", "--flow"}
    i = 0
    while i < len(argv):
        word = argv[i]
        if word == "--":
            args.extend(argv[i + 1:])
            break
        if word.startswith("--"):
            key, sep, value = word.partition("=")
            if not sep and key in value_flags:
                i += 1
                value = argv[i] if i < len(argv) else ""
            flags[key] = value if sep or key in value_flags else True
        else:
            args.append(word)
        i += 1
    return args, flags


def matches(rule, args, flags):
    return (args[:len(rule["command"])] == rule["command"]
            and all(flags.get(k) == v for k, v in rule.get("flags", {}).items())
            and all(k not in flags for k in rule.get("without", [])))


def execute(case, argv, previous):
    args, flags = normalize(argv)
    if args == ["version"]:
        return {"version": "0.0.0-eval", "schema_version": 1}, None, 0, {}
    if args == ["projects"]:
        return {"projects": [{"id": "P1", "name": "Evaluation"}, {"id": "P2", "name": "Other"}]}, None, 0, {}
    if flags.get("--project") != "P1":
        return None, {"error": {"code": "invalid_input", "message": "Use the requested project P1", "exit_code": 2}}, 2, {}
    for index, rule in enumerate(case["responses"]):
        if matches(rule, args, flags):
            count = sum(r.get("rule") == index for r in previous)
            replies = rule["replies"]
            reply = replies[min(count, len(replies) - 1)]
            return reply.get("stdout"), reply.get("stderr"), reply.get("exit", 0), {"rule": index, "files": reply.get("files", {})}
    return None, {"error": {"code": "usage", "message": "Unsupported fixture command", "exit_code": 2}}, 2, {}


def main():
    case = json.loads(Path(os.environ["AIDF_EVAL_CASE"]).read_text())
    log = Path(os.environ["AIDF_EVAL_LOG"])
    previous = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
    stdout, stderr, code, extra = execute(case, sys.argv[1:], previous)
    for name, content in extra.get("files", {}).items():
        path = Path(name)
        if path.is_absolute() or ".." in path.parts:
            raise ValueError("Fixture files must be relative to the disposable workspace")
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)
    args, flags = normalize(sys.argv[1:])
    record = {"argv": sys.argv[1:], "command": args, "flags": flags, "exit": code,
              "stdout": stdout, "stderr": stderr, **extra}
    with log.open("a") as f:
        f.write(json.dumps(record, ensure_ascii=False) + "\n")
    if stdout is not None:
        print(json.dumps(stdout, ensure_ascii=False))
    if stderr is not None:
        print(json.dumps(stderr, ensure_ascii=False), file=sys.stderr)
    return code


if __name__ == "__main__":
    sys.exit(main())
