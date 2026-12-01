from decimal import Decimal
import unittest

from audit_efficiency_usage import audit_usage


class AuditTests(unittest.TestCase):
    def row(self, **changes):
        return {"branch_id": "branch", "resource_id": "water", "period": "2026-10", "unit": "м³", "quantity": "0", "coverage": "complete", **changes}

    def test_zero_and_canonical_units_match_exactly(self):
        result = audit_usage({("branch", "WATER", "2026-10"): Decimal(0)}, [self.row()])
        self.assertTrue(result["passed"])
        self.assertEqual(result["matched_rows"], 1)

    def test_missing_and_incomplete_rows_are_not_zero(self):
        expected = {("branch", "WATER", "2026-10"): Decimal(0)}
        self.assertIn("missing_server_row", audit_usage(expected, [])["failure_counts"])
        self.assertIn("incomplete_quantity", audit_usage(expected, [self.row(coverage="missing_reading")])["failure_counts"])

    def test_precision_and_units_are_not_coerced(self):
        expected = {("branch", "WATER", "2026-10"): Decimal("9007199254740993.01")}
        self.assertTrue(audit_usage(expected, [self.row(quantity="9007199254740993.01")])["passed"])
        self.assertIn("quantity_mismatch", audit_usage(expected, [self.row(quantity="9007199254740993.02")])["failure_counts"])
        self.assertIn("unit_mismatch", audit_usage(expected, [self.row(unit="kWh")])["failure_counts"])

    def test_duplicates_extras_and_nonfinite_quantities_fail(self):
        expected = {("branch", "WATER", "2026-10"): Decimal(0)}
        self.assertIn("duplicate_server_key", audit_usage(expected, [self.row(), self.row()])["failure_counts"])
        self.assertIn("unexpected_server_row", audit_usage(expected, [self.row(), self.row(branch_id="extra")])["failure_counts"])
        for value in ("NaN", "Infinity", "-1", ""):
            with self.subTest(value=value):
                self.assertIn("invalid_quantity", audit_usage(expected, [self.row(quantity=value)])["failure_counts"])


if __name__ == "__main__":
    unittest.main()
