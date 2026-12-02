"""An interrupted join leaves the release parts available for an offline retry."""

import hashlib
import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("fetch-models.sh").resolve()


class ModelDownloadTest(unittest.TestCase):
    def test_resume_reuses_parts_after_an_interrupted_join(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            digest = hashlib.sha256(b"abcxyz").hexdigest()
            manifest = root / "manifest.json"
            manifest.write_text(json.dumps({
                "name": "dfine-m-obj365", "file": "model.onnx", "sizeBytes": 6, "sha256": digest,
            }), encoding="utf-8")
            incoming = root / ".incoming" / digest
            incoming.mkdir(parents=True)
            for number, data in enumerate((b"abc", b"xyz")):
                (incoming / f"model.onnx.part-{number:02}").write_bytes(data)
            # Older downloaders joined directly into the final incoming name.
            (incoming / "model.onnx").write_bytes(b"a")
            gh = root / "gh"
            gh.write_text(
                "#!/bin/sh\ncase $2 in\n"
                "view) printf '3 model.onnx.part-00\\n3 model.onnx.part-01\\n';;\n"
                "download) exit 0;;\n*) exit 1;;\nesac\n", encoding="utf-8",
            )
            gh.chmod(0o755)
            subprocess.run(["bash", str(SCRIPT), str(root), str(manifest)], check=True,
                           env={**os.environ, "PATH": f"{root}:{os.environ['PATH']}"}, capture_output=True)
            self.assertEqual((root / "dfine-obj365/official/model.onnx").read_bytes(), b"abcxyz")
            self.assertFalse(incoming.exists())
