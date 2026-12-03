"""Check distribution invariants, not the skill's prose or model decisions."""
import hashlib
import importlib.util
import json
from pathlib import Path
import shutil
import tempfile
import unittest
import zipfile

spec = importlib.util.spec_from_file_location("build_plugins", Path(__file__).with_name("build-plugins.py"))
pack = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pack)


class PluginPackages(unittest.TestCase):
    def test_archives_are_self_contained_identical_skills_and_reproducible(self):
        with tempfile.TemporaryDirectory() as a, tempfile.TemporaryDirectory() as b:
            names = pack.build(a)
            pack.build(b)
            inventories = []
            for name in names:
                path = Path(a) / name
                self.assertEqual(path.read_bytes(), (Path(b) / name).read_bytes())
                with zipfile.ZipFile(path) as archive:
                    files = archive.namelist()
                    self.assertTrue(all(not n.startswith("/") and ".." not in Path(n).parts for n in files))
                    skills = {n: archive.read(n) for n in files if n.startswith("skills/")}
                    inventories.append(skills)
                    for n, content in skills.items():
                        self.assertEqual(content, (pack.SOURCE / n).read_bytes())
                    self.assertIn("skills/aidf/SKILL.md", skills)
                    manifest = "plugin.json" if "codex" in name else ".claude-plugin/plugin.json"
                    self.assertEqual(json.loads(archive.read(manifest))["name"], "aidf")
                    self.assertFalse(any("marketplace" in n or "evals/" in n for n in files))
            self.assertTrue(any(n.endswith(".plugin") for n in names), "Cowork .plugin package")
            self.assertTrue(all(i == inventories[0] for i in inventories))
            for line in (Path(a) / "checksums.txt").read_text().splitlines():
                digest, name = line.split("  ")
                self.assertEqual(hashlib.sha256((Path(a) / name).read_bytes()).hexdigest(), digest)

    def test_claude_marketplace_follows_release_branch(self):
        # Follow the same branch as Codex so the plugin changes only after the matching CLI is on the mirror.
        market = json.loads((pack.SOURCE.parents[1] / ".claude-plugin/marketplace.json").read_text())
        self.assertEqual([p["source"] for p in market["plugins"]], [{
            "source": "git-subdir",
            "url": "https://github.com/Synapsoft/ai-data-foundry-cli.git",
            "path": "plugins/aidf",
            "ref": "releases",
        }])

    def test_stale_manifest_is_rejected(self):
        with tempfile.TemporaryDirectory() as d:
            source = Path(d) / "aidf"
            shutil.copytree(pack.SOURCE, source)
            (source / ".codex-plugin/plugin.json").write_text('{}')
            with self.assertRaisesRegex(ValueError, "Stale"):
                pack.validate(source)

    def test_external_reference_and_symlink_are_rejected(self):
        with tempfile.TemporaryDirectory() as d:
            source = Path(d) / "aidf"
            shutil.copytree(pack.SOURCE, source)
            skill = source / "skills/aidf/SKILL.md"
            with skill.open("a") as f:
                f.write("\n[escape](../../../../outside.md)\n")
            with self.assertRaisesRegex(ValueError, "escaping"):
                pack.validate(source)
            shutil.copyfile(pack.SOURCE / "skills/aidf/SKILL.md", skill)
            (source / "skills/aidf/secret").symlink_to("/etc/passwd")
            with self.assertRaisesRegex(ValueError, "Symlink"):
                pack.validate(source)


if __name__ == "__main__":
    unittest.main()
