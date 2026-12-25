import os
import pathlib
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "tools" / "compare-throughput.sh"


class CompareThroughputWorkflowTest(unittest.TestCase):
    def test_requires_python_before_starting_services(self):
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            fake_lab = root / "lab.sh"
            log = root / "calls.log"
            fake_lab.write_text(f"#!/bin/sh\necho \\\"$*\\\" >> {str(log)!r}\n", encoding="utf-8")
            fake_lab.chmod(0o755)
            result = subprocess.run(
                [str(SCRIPT), "REF-06"], cwd=ROOT, text=True, capture_output=True,
                env=os.environ | {
                    "SCREENINGLAB_LAB_COMMAND": str(fake_lab),
                    "SCREENINGLAB_SESSION_FILE": str(root / "session.json"),
                    "SCREENINGLAB_PYTHON": str(root / "missing-python3"),
                }, check=False,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("Python 3 is required", result.stderr)
            self.assertFalse(log.exists())

    def test_refuses_existing_session_before_starting_services(self):
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            session = root / "session.json"
            session.write_text("{}", encoding="utf-8")
            fake_lab = root / "lab.sh"
            log = root / "calls.log"
            fake_lab.write_text(f"#!/bin/sh\necho \\\"$*\\\" >> {str(log)!r}\n", encoding="utf-8")
            fake_lab.chmod(0o755)
            result = subprocess.run(
                [str(SCRIPT), "REF-06"], cwd=ROOT, text=True, capture_output=True,
                env=os.environ | {"SCREENINGLAB_LAB_COMMAND": str(fake_lab),
                                  "SCREENINGLAB_SESSION_FILE": str(session)}, check=False,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("no active or recorded session", result.stderr)
            self.assertFalse(log.exists())


if __name__ == "__main__":
    unittest.main()
