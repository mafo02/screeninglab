import json
import os
import pathlib
import subprocess
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "tools" / "compare-nodes.sh"
RUN_ID = "00000000-0000-4000-8000-000000000001"


class CompareNodesWorkflowTest(unittest.TestCase):
    def run_workflow(self, mode):
        with tempfile.TemporaryDirectory() as directory:
            temp = pathlib.Path(directory)
            fake = temp / "fake-lab.sh"
            session = temp / "session.json"
            log = temp / "calls.log"
            response = temp / "response.json"
            fake.write_text(
                "#!/bin/sh\n"
                "set -eu\n"
                f"echo \\\"$*\\\" >> {str(log)!r}\n"
                "case \"$1\" in\n"
                "  up) echo active > \"$SCREENINGLAB_SESSION_FILE\" ;;\n"
                f"  run) echo 'Run  {RUN_ID}' ;;\n"
                "  down) rm -f \"$SCREENINGLAB_SESSION_FILE\" ;;\n"
                "  cmp)\n"
                "    case \"$COMPARE_MODE\" in\n"
                "      execution-failure) echo 'manager comparison failed' >&2; exit 7 ;;\n"
                "      malformed-json) printf '{' ;;\n"
                "      *) cat \"$COMPARE_RESPONSE_FILE\" ;;\n"
                "    esac ;;\n"
                "esac\n",
                encoding="utf-8",
            )
            fake.chmod(0o755)
            values = {
                "equivalent": {"functional": {"classification": "COMPARABLE"}, "functionalDetails": {"equivalent": True}, "kernelBenchmark": {"classification": "INSUFFICIENT_EVIDENCE"}},
                "inequivalent": {"functional": {"classification": "COMPARABLE"}, "functionalDetails": {"equivalent": False}},
                "missing": {"functional": {"classification": "COMPARABLE"}},
                "invalid": {"functional": {"classification": "UNKNOWN"}, "functionalDetails": {"equivalent": True}},
            }
            response.write_text(json.dumps(values.get(mode, {})), encoding="utf-8")
            environment = os.environ | {
                "SCREENINGLAB_LAB_COMMAND": str(fake),
                "SCREENINGLAB_SESSION_FILE": str(session),
                "COMPARE_RESPONSE_FILE": str(response),
                "COMPARE_MODE": mode,
            }
            completed = subprocess.run(
                [str(SCRIPT), "handcrafted", "java", "go"],
                cwd=ROOT,
                env=environment,
                text=True,
                capture_output=True,
                check=False,
            )
            calls = log.read_text(encoding="utf-8") if log.exists() else ""
            return completed, calls, session.exists()

    def test_equivalent_workflow_succeeds_when_kernel_comparability_is_insufficient(self):
        result, calls, active = self.run_workflow("equivalent")
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        self.assertIn("Functional equivalent: true", result.stdout)
        self.assertIn("Retained java Run", result.stdout)
        self.assertIn("Retained go Run", result.stdout)
        self.assertIn("down", calls)
        self.assertFalse(active)

    def test_inequivalent_missing_and_invalid_responses_fail_and_clean_up(self):
        for mode in ("inequivalent", "missing", "invalid", "malformed-json"):
            with self.subTest(mode=mode):
                result, calls, active = self.run_workflow(mode)
                self.assertNotEqual(result.returncode, 0)
                if mode == "malformed-json":
                    self.assertIn("invalid comparison JSON", result.stderr)
                else:
                    self.assertIn("functional comparison did not establish equivalence", result.stderr)
                self.assertIn("down", calls)
                self.assertFalse(active)
                self.assertIn("Retained java Run", result.stdout)
                self.assertIn("Retained go Run", result.stdout)

    def test_comparison_execution_failure_preserves_diagnostic_and_cleans_up(self):
        result, calls, active = self.run_workflow("execution-failure")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("manager comparison failed", result.stderr)
        self.assertIn("Retained java Run", result.stdout)
        self.assertIn("Retained go Run", result.stdout)
        self.assertIn("down", calls)
        self.assertFalse(active)

    def test_missing_python_fails_before_services_start(self):
        with tempfile.TemporaryDirectory() as directory:
            temp = pathlib.Path(directory)
            fake = temp / "fake-lab.sh"
            session = temp / "session.json"
            log = temp / "calls.log"
            fake.write_text(f"#!/bin/sh\necho \"$*\" >> {str(log)!r}\n", encoding="utf-8")
            fake.chmod(0o755)
            result = subprocess.run(
                [str(SCRIPT), "handcrafted", "java", "go"],
                cwd=ROOT,
                env=os.environ | {
                    "SCREENINGLAB_LAB_COMMAND": str(fake),
                    "SCREENINGLAB_SESSION_FILE": str(session),
                    "SCREENINGLAB_PYTHON": str(temp / "missing-python3"),
                },
                text=True,
                capture_output=True,
                check=False,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("Python 3 is required", result.stderr)
            self.assertFalse(log.exists())
            self.assertFalse(session.exists())


if __name__ == "__main__":
    unittest.main()
