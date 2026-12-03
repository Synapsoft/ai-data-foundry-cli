#!/usr/bin/env python3
"""Build private/local Claude and Codex packages from one skill source (stdlib only)."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import zipfile

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "plugins/aidf"


def encoded(value):
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode()


def manifests(source=SOURCE):
    portable = json.loads((source / "plugin.json").read_text())
    common = {k: portable[k] for k in ("name", "version", "description", "author")}
    codex = dict(common, skills="./skills/", **portable["extensions"]["com.openai"])
    return {".claude-plugin/plugin.json": encoded(common),
            ".codex-plugin/plugin.json": encoded(codex)}


def validate(source=SOURCE):
    portable = json.loads((source / "plugin.json").read_text())
    if portable.get("$schema") != "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json":
        raise ValueError("Missing portable schema")
    if not re.fullmatch(r"\d+\.\d+\.\d+", portable["version"]):
        raise ValueError("Expected a stable three-part plugin version")
    skill = source / "skills/aidf/SKILL.md"
    minimum = re.findall(r"Minimum CLI release: (\d+\.\d+\.\d+)\.", skill.read_text())
    if minimum != [portable["version"]]:
        raise ValueError("The skill minimum CLI release must match the plugin version")
    for path, content in manifests(source).items():
        if not (source / path).exists() or (source / path).read_bytes() != content:
            raise ValueError(f"Stale {path}; run build-plugins.py --sync")
    skill_root = source / "skills/aidf"
    for path in source.rglob("*"):
        if path.is_symlink():
            raise ValueError(f"Symlink in plugin: {path}")
        if not path.is_file():
            continue
        if path.name == "SKILL.md":
            text = path.read_text()
            if not text.startswith("---\nname: aidf\ndescription: "):
                raise ValueError("Invalid skill frontmatter")
        if path.suffix == ".md":
            for target in re.findall(r"\]\(([^)]+)\)", path.read_text()):
                if "://" in target or target.startswith("#"):
                    continue
                linked = (path.parent / target.split("#")[0]).resolve()
                if not linked.is_relative_to(skill_root.resolve()) or not linked.is_file():
                    raise ValueError(f"Missing or escaping skill reference: {path}: {target}")
    return portable


def build(output, source=SOURCE):
    metadata = validate(source)
    output = Path(output).resolve()
    if output.is_relative_to(source.resolve()):
        raise ValueError("Output must be outside the plugin source")
    output.mkdir(parents=True, exist_ok=True)
    shared = sorted(p for p in (source / "skills").rglob("*") if p.is_file())
    # Explicit allowlist: never package surrounding config, eval secrets, or unrelated files.
    # Cowork installs the Claude plugin layout from a zip uploaded with the .plugin extension.
    targets = {"claude": ([source / ".claude-plugin/plugin.json"], "zip"),
               "cowork": ([source / ".claude-plugin/plugin.json"], "plugin"),
               "codex": ([source / "plugin.json", source / ".codex-plugin/plugin.json"], "zip")}
    checksums = []
    for host, (extra, ext) in targets.items():
        archive = output / f"aidf-{host}_{metadata['version']}.{ext}"
        with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as z:
            for path in sorted(shared + extra):
                info = zipfile.ZipInfo(path.relative_to(source).as_posix(), (2026, 1, 1, 0, 0, 0))
                info.compress_type = zipfile.ZIP_DEFLATED
                info.external_attr = 0o100644 << 16
                z.writestr(info, path.read_bytes())
        checksums.append(f"{hashlib.sha256(archive.read_bytes()).hexdigest()}  {archive.name}")
    (output / "checksums.txt").write_text("\n".join(checksums) + "\n")
    return [line.split("  ")[1] for line in checksums]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT / "dist/plugins")
    parser.add_argument("--sync", action="store_true", help="Update host manifests from plugin.json")
    parser.add_argument("--check", action="store_true", help="Validate without building archives")
    parser.add_argument("--release-version", help="Expected version from the stable release tag")
    args = parser.parse_args()
    if args.sync:
        for name, content in manifests().items():
            path = SOURCE / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(content)
    metadata = validate()
    if args.release_version and metadata["version"] != args.release_version:
        parser.error("The plugin version must match the release tag")
    if args.check:
        print("Plugin source and host manifests are consistent")
    else:
        for name in build(args.output):
            print(args.output / name)


if __name__ == "__main__":
    main()
