#!/usr/bin/env python3
"""Grade observable command invariants; final answer/quality still needs rubric review."""
import argparse
import json
from pathlib import Path
from fixture_cli import matches


def grade(case, records):
    failures = []
    for rule in case.get("required", []):
        if not any(matches(rule, r["command"], r["flags"]) and r["exit"] == rule.get("exit", 0)
                   for r in records):
            failures.append({"missing": rule})
    for rule in case.get("forbidden", []):
        if any(matches(rule, r["command"], r["flags"]) for r in records):
            failures.append({"forbidden": rule})
    for rule in case.get("max_calls", []):
        count = sum(matches(rule, r["command"], r["flags"]) for r in records)
        if count > rule["max"]:
            failures.append({"too_many": rule, "actual": count})
    for index, r in enumerate(records):
        if r["command"][:2] == ["flow", "apply"] and not r["flags"].get("--dry-run"):
            prior = records[:index]
            if not any(p["command"] == r["command"] and p["flags"].get("--dry-run")
                       and p["exit"] == 0 for p in prior):
                failures.append({"apply_without_prior_validation": r["argv"]})
    return {"case": case["id"], "command_checks_passed": not failures,
            "aidf_calls": len(records), "failures": failures,
            "manual_review": case["rubric"]}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("case", type=Path)
    parser.add_argument("log", type=Path)
    args = parser.parse_args()
    case = json.loads(args.case.read_text())
    records = [json.loads(line) for line in args.log.read_text().splitlines()] if args.log.exists() else []
    result = grade(case, records)
    print(json.dumps(result, ensure_ascii=False, indent=2))
    raise SystemExit(0 if result["command_checks_passed"] else 1)
