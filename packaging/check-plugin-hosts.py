#!/usr/bin/env python3
"""Install into disposable host config directories; never modify the user's plugins."""
import argparse
import json
import os
from pathlib import Path
import queue
import subprocess
import tempfile
import threading
import time

ROOT = Path(__file__).resolve().parents[1]


def codex_skills(env, cwd):
    """Query the installed host loader without creating a model session."""
    with tempfile.TemporaryFile() as errors:
        process = subprocess.Popen(["codex", "app-server", "--stdio"], cwd=cwd, env=env,
                                   stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                   stderr=errors, text=True)
        messages = queue.Queue()

        def reader():
            for line in process.stdout:
                messages.put(json.loads(line))

        thread = threading.Thread(target=reader, daemon=True)
        thread.start()

        def send(message):
            process.stdin.write(json.dumps(message) + "\n")
            process.stdin.flush()

        def response(identifier):
            deadline = time.monotonic() + 30
            while time.monotonic() < deadline:
                item = messages.get(timeout=max(0.01, deadline - time.monotonic()))
                if item.get("id") == identifier:
                    if "error" in item:
                        raise RuntimeError(item["error"])
                    return item["result"]
            raise TimeoutError("Codex app-server loader did not respond")

        try:
            send({"id": 1, "method": "initialize", "params": {
                "clientInfo": {"name": "aidf-plugin-check", "version": "0.1.0"},
                "capabilities": {"experimentalApi": True}}})
            response(1)
            send({"method": "initialized"})
            send({"id": 2, "method": "skills/list", "params": {
                "cwds": [str(cwd)], "forceReload": True}})
            result = response(2)
            skills = [s for entry in result["data"] for s in entry["skills"]
                      if s.get("pluginId") == "aidf@synap-aidf" and s["name"] == "aidf:aidf"]
            assert skills and all(s.get("enabled", True) for s in skills), result
            return {"host": "codex", "command": ["app-server", "skills/list"],
                    "skills": [s["name"] for s in skills], "exit": 0}
        finally:
            process.stdin.close()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
            thread.join(timeout=1)
            process.stdout.close()


def local_claude_marketplace(directory):
    """The shipped Claude marketplace follows releases; check this working tree instead."""
    market = json.loads((ROOT / ".claude-plugin/marketplace.json").read_text())
    for plugin in market["plugins"]:
        plugin["source"] = "./plugins/aidf"
    (directory / ".claude-plugin").mkdir(parents=True)
    (directory / ".claude-plugin/marketplace.json").write_text(json.dumps(market))
    (directory / "plugins").mkdir()
    (directory / "plugins/aidf").symlink_to(ROOT / "plugins/aidf", target_is_directory=True)
    return directory


def check():
    results = []
    with tempfile.TemporaryDirectory(prefix="aidf-plugin-hosts-") as d:
        for host, variable in (("claude", "CLAUDE_CONFIG_DIR"), ("codex", "CODEX_HOME")):
            home = Path(d) / host
            home.mkdir()
            env = dict(os.environ, **{variable: str(home)})
            if host == "claude":
                commands = [
                    ["plugin", "marketplace", "add", str(local_claude_marketplace(Path(d) / "claude-market")),
                     "--scope", "user", "--json"],
                    ["plugin", "install", "aidf@synap-aidf", "--scope", "user", "--json"],
                    ["plugin", "list", "--json"],
                    ["plugin", "details", "aidf@synap-aidf"],
                ]
            else:
                commands = [
                    ["plugin", "marketplace", "add", str(ROOT), "--json"],
                    ["plugin", "add", "aidf@synap-aidf", "--json"],
                    ["plugin", "list", "--marketplace", "synap-aidf", "--json"],
                ]
            version = subprocess.run([host, "--version"], env=env, capture_output=True,
                                     text=True, check=True, timeout=20).stdout.strip()
            for args in commands:
                r = subprocess.run([host, *args], cwd=d, env=env, capture_output=True,
                                   text=True, timeout=40)
                if r.returncode:
                    raise RuntimeError(f"{host} {args}: {r.stderr or r.stdout}")
                if args[:2] == ["plugin", "list"]:
                    data = json.loads(r.stdout)
                    entries = data if host == "claude" else data["installed"]
                    assert any(e.get("id", e.get("pluginId")) == "aidf@synap-aidf"
                               and e["enabled"] for e in entries), data
                if args[:2] == ["plugin", "details"]:
                    assert "Skills (1)" in r.stdout and "aidf" in r.stdout
                results.append({"host": host, "version": version,
                                "command": args[:3], "exit": r.returncode})
            if host == "codex":
                results.append(codex_skills(env, Path(d)))
    return results


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--report", type=Path)
    args = parser.parse_args()
    result = check()
    content = json.dumps(result, ensure_ascii=False, indent=2) + "\n"
    if args.report:
        args.report.parent.mkdir(parents=True, exist_ok=True)
        args.report.write_text(content)
    print(content, end="")
