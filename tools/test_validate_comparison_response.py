import importlib.util
import pathlib
import unittest


MODULE_PATH = pathlib.Path(__file__).with_name("validate-comparison-response.py")
SPEC = importlib.util.spec_from_file_location("comparison_response", MODULE_PATH)
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class ComparisonResponseTest(unittest.TestCase):
    def test_accepts_comparable_equivalent_response_even_when_performance_is_insufficient(self):
        value = {
            "functional": {"classification": "COMPARABLE"},
            "functionalDetails": {"equivalent": True},
            "kernelBenchmark": {"classification": "INSUFFICIENT_EVIDENCE"},
        }
        self.assertTrue(MODULE.is_functionally_equivalent(value))

    def test_rejects_inequivalence_missing_fields_and_invalid_classification(self):
        base = {
            "functional": {"classification": "COMPARABLE"},
            "functionalDetails": {"equivalent": True},
        }
        for value in (
            {"functional": {"classification": "COMPARABLE"}, "functionalDetails": {"equivalent": False}},
            {"functional": {"classification": "INSUFFICIENT_EVIDENCE"}, "functionalDetails": {"equivalent": True}},
            {"functional": {"classification": "NOT_COMPARABLE"}, "functionalDetails": {"equivalent": True}},
            {"functional": {"classification": "COMPARABLE"}},
            {"functionalDetails": {"equivalent": True}},
            {"functional": {"classification": "COMPARABLE"}, "functionalDetails": {"equivalent": "true"}},
            None,
        ):
            self.assertFalse(MODULE.is_functionally_equivalent(value), value)


if __name__ == "__main__":
    unittest.main()
