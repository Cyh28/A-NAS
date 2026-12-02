"""Prepare a restore candidate without touching the running workspace database."""

import gzip
import sqlite3
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("prepare-workspace-restore.sh").resolve()


class WorkspaceRestoreTest(unittest.TestCase):
    def test_validate_before_switching_and_clean_failed_candidates(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            backups = root / "backups"
            backups.mkdir()
            archive = backups / "workspace-2026-12-02.db.gz"
            live = root / "workspace.db"
            live.write_bytes(b"running database")
            plain = root / "backup.db"
            with sqlite3.connect(plain) as db:
                db.execute("CREATE TABLE pages(id, latest_version)")
                db.execute("CREATE TABLE versions(page_id, version)")
            valid = gzip.compress(plain.read_bytes())

            def prepare():
                return subprocess.run(["bash", str(SCRIPT), "2026-12-02"], cwd=root,
                                      capture_output=True, text=True)

            for invalid in (valid[:-2], gzip.compress(b"not SQLite"), gzip.compress(b"")):
                archive.write_bytes(invalid)
                self.assertNotEqual(prepare().returncode, 0)
                self.assertEqual(list(root.glob("restore-*")), [])
                self.assertEqual(live.read_bytes(), b"running database")

            archive.write_bytes(valid)
            prepared = prepare()
            self.assertEqual(prepared.returncode, 0, prepared.stderr)
            candidate = Path(prepared.stdout.strip()) / "workspace.db"
            self.assertEqual(candidate.read_bytes(), plain.read_bytes())
            self.assertEqual(candidate.stat().st_mode & 0o777, 0o600)
            self.assertEqual(live.read_bytes(), b"running database")
