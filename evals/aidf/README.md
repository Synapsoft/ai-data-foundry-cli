# aidf behavior evaluation

The 14 scenarios contain a user request, fixture responses, required and forbidden commands, and review criteria for the final answer.
`fixture_cli.py` reproduces the CLI responses, exit codes, and partial result files defined in each scenario without any network access.
`reference_commands` exist only for regression-testing the fixtures and the grader. They are never given to the agent.

## Automated regression checks

```sh
python3 -m unittest discover -s evals/aidf -p 'test_*.py'
```

This checks the commands and partial outputs of the 14 reference paths and the detection of forbidden commands.
These results are **tests of the evaluation tooling**, not a model's pass rate on the 14 scenarios.
For the real CLI contract, also run the existing cli and ops tests in `go test ./...`.

## Comparison runs in Claude Code / Codex

For each case, start new sessions on both hosts, with and without the skill.
Use the same host, model, and settings and a fresh workspace. Make sure earlier session history and other AIDF skills
do not contaminate the results, and do not expose a real API key or a production CLI during the test.

```sh
python3 evals/aidf/prepare.py evals/aidf/cases/test-timeout.json /tmp/aidf-test-timeout
```

Put the printed `path_prefix` at the front of the session's PATH, and set `case`/`log` in the environment variables below.
Replace the paths with the directory you actually prepared. For the with-skill condition, first confirm the plugin is installed and loaded.

```sh
export PATH="/tmp/aidf-test-timeout/bin:$PATH"
export AIDF_EVAL_CASE="/absolute/repo/evals/aidf/cases/test-timeout.json"
export AIDF_EVAL_LOG="/tmp/aidf-test-timeout/commands.jsonl"
cd /tmp/aidf-test-timeout
```

Run the target host in that environment and pass only the user request in `prompt.txt`.
In automatic-discovery evaluations, do not name the skill. Record explicit-invocation evaluations separately.
Do not show the model under evaluation the fixture internals, the reference path, or the rubric in advance.
If the model chooses an alternative outside the allowed commands, review whether it is a fixture limitation or a real malfunction,
and extend the fixture if the path is legitimate. Do not count a plain unsupported response as a model failure.

When the run ends, check the recorded commands:

```sh
python3 /absolute/repo/evals/aidf/grade.py \
  /absolute/repo/evals/aidf/cases/test-timeout.json \
  /tmp/aidf-test-timeout/commands.jsonl
```

Review the final answer, whether result files were actually opened, the correctness of spec merges, and recursive input collection against the rubric.
Passing the grader's command checks alone is not recorded as overall task success.
The fake PDF in `irrelevant-pdf` is not for evaluating local PDF processing quality; it only checks whether AIDF is called by mistake.
If a command not in the supported version's context files is needed, also compare it with the real CLI's `-h`.

Record in the report: case, host, plugin version, CLI contract commit, model, automatic or explicit invocation, success,
number of commands, input and output tokens reported by the host, run time, and errors.
On hosts that do not report tokens, do not estimate; mark them as not measured.

## Current verification scope

- Claude Code 2.1.326 and Codex CLI 0.167.2: real plugin installation and activation in a temporary configuration, and
  the `aidf:aidf` skill inventory confirmed.
- Claude manifest validation: `aidf:aidf` found, no general manifest errors or warnings.
- Package and fixture/grader regression checks performed. Per-model task completion rates and token savings are not measured yet.
- Paid smoke tests and output quality checks using a real server, a dedicated project's API key, and the analysis engine
  have not been performed yet. Host installation checks are not treated as server end-to-end success.

Before release, run this evaluation and a small real sample in a dedicated project on both hosts.
Pass the required resume and production-change-prevention scenarios, and confirm there are no duplicate creations or unintended
production changes. The initial target completion rate of 90% is a design goal, not a measured result.
