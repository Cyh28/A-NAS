"""Deployment reports compare two committed revisions, even from an older checkout."""
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("undeployed.sh").resolve()


class DeploymentRangeTest(unittest.TestCase):
    def test_report_reads_the_requested_ref_and_rejects_an_unrelated_deployment(self):
        with tempfile.TemporaryDirectory() as directory:
            def git(*args):
                return subprocess.check_output(["git", *args], cwd=directory, text=True).strip()

            git("init", "-q")
            git("config", "user.email", "test@example.invalid")
            git("config", "user.name", "Test")
            git("commit", "-qm", "deployed", "--allow-empty")
            deployed = git("rev-parse", "--short=12", "HEAD")
            current = Path(directory, "docs/status/CURRENT.md")
            current.parent.mkdir(parents=True)
            current.write_text(f"- 已部署：`{deployed}`\n", encoding="utf-8")
            git("add", ".")
            git("commit", "-qm", "record installed version")
            target = git("rev-parse", "HEAD")
            git("checkout", "-q", "--detach", deployed)

            def report(ref):
                return subprocess.run(["bash", str(SCRIPT), ref], cwd=directory, capture_output=True, text=True)

            ran = report(target)
            self.assertEqual(ran.returncode, 0, ran.stderr)
            self.assertIn(deployed, ran.stdout)
            git("switch", "--orphan", "other-history")
            current.parent.mkdir(parents=True, exist_ok=True)
            current.write_text(f"- 已部署：`{deployed}`\n", encoding="utf-8")
            git("add", ".")
            git("commit", "-qm", "unrelated record")
            self.assertNotEqual(report("HEAD").returncode, 0)
