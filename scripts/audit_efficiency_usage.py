"""Read-only comparison of archive reference volumes and exported monthly_usage.

Export the explicitly selected synthetic branch/month scope with PostgreSQL COPY.
This utility accepts CSV files, never credentials or a database connection.
"""
import argparse
from collections import Counter
import csv
from decimal import Decimal, InvalidOperation
import hashlib
import json
from pathlib import Path

from efficiency_baseline import Archive, UNITS


def resource_id(value):
    return "WATER" if value == "water" else value


def unit_id(value):
    return "m3" if value in ("м³", "м3", "m³") else value


def decimal_value(value):
    try:
        result = Decimal(value)
    except (InvalidOperation, ValueError, TypeError):
        return None
    return result if result.is_finite() and result >= 0 else None


def audit_usage(reference, server_rows):
    actual = {}
    failures = []
    for row in server_rows:
        key = row["branch_id"], resource_id(row["resource_id"]), row["period"]
        if key in actual:
            failures.append({"key": key, "reason": "duplicate_server_key"})
        actual[key] = row
    matched = 0
    for key, expected in sorted(reference.items()):
        row = actual.get(key)
        reason = None
        if row is None:
            reason = "missing_server_row"
        elif row["coverage"] != "complete":
            reason = "incomplete_quantity"
        elif unit_id(row["unit"]) != UNITS.get(key[1]):
            reason = "unit_mismatch"
        elif decimal_value(row["quantity"]) is None:
            reason = "invalid_quantity"
        elif decimal_value(row["quantity"]) != expected:
            reason = "quantity_mismatch"
        else:
            matched += 1
        if reason:
            failures.append({"key": key, "reason": reason})
    extras = sorted(set(actual) - set(reference))
    for key in extras:
        failures.append({"key": key, "reason": "unexpected_server_row"})
    return {"passed": not failures, "reference_rows": len(reference), "export_rows": len(server_rows), "matched_rows": matched, "failure_counts": dict(sorted(Counter(f["reason"] for f in failures).items())), "examples": failures[:10]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--archive", type=Path, default=Path(__file__).resolve().parents[1] / "postcode_energy_synthetic.zip")
    parser.add_argument("--usage-csv", type=Path, required=True)
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    archive = Archive(args.archive)
    reference = {}
    for key, rows in archive.consumption.items():
        values = [decimal_value(row["consumption"]) for row in rows]
        if any(value is None for value in values) or any(row["quality"] != "ok" or row["unit"] != UNITS.get(key[1]) for row in rows):
            parser.error("invalid reference consumption in archive")
        reference[key] = sum(values, Decimal(0))
    with args.usage_csv.open(encoding="utf-8-sig", newline="") as source:
        reader = csv.DictReader(source)
        required = {"branch_id", "resource_id", "period", "unit", "quantity", "coverage"}
        if not required <= set(reader.fieldnames or []):
            parser.error("CSV must contain branch_id,resource_id,period,unit,quantity,coverage")
        rows = list(reader)
    result = {"archive_sha256": archive.sha256, "export_sha256": hashlib.sha256(args.usage_csv.read_bytes()).hexdigest(), "source": "read_only_postgresql_monthly_usage_export", **audit_usage(reference, rows)}
    text = json.dumps(result, ensure_ascii=False, indent=2, allow_nan=False) + "\n"
    if args.output:
        args.output.write_text(text, encoding="utf-8")
    else:
        print(text)
    raise SystemExit(0 if result["passed"] else 1)


if __name__ == "__main__":
    main()
