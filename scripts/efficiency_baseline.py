"""Offline candidate for #30. Never changes the server, database, or source archive.

Only the frozen baseline year is used for fitting. Anomaly labels are evaluation
data, never training exclusions/features. Python standard library only.
"""
from __future__ import annotations

import argparse
import calendar
from collections import Counter
import csv
import hashlib
import io
import itertools
import json
import math
from pathlib import Path
import zipfile


UNITS = {"EL": "kWh", "HEAT": "Gcal", "GAS": "m3", "WATER": "m3"}


def finite(value):
    try:
        result = float(value)
    except (ValueError, TypeError):
        return None
    return result if math.isfinite(result) else None


def number(value):
    result = finite(value)
    return result if result is not None and result >= 0 else None


def features(resource, heating):
    if resource == "WATER":
        return ["days", "open_hours", "visitors"]
    if resource in ("HEAT", "GAS"):
        return ["days", "hdd18"]
    if resource == "EL" and heating in ("electric", "gas", "district_heat"):
        return ["days", "open_hours", "visitors", "cdd22"] + (["hdd18"] if heating == "electric" else [])
    return []


def least_squares(columns, target):
    """Scaled modified Gram-Schmidt; reject dependent predictor subsets."""
    q, r, scales = [], [], []
    for column in columns:
        scale = math.sqrt(sum(x * x for x in column))
        if scale <= 1e-12:
            return None
        scales.append(scale)
        residual = [x / scale for x in column]
        projections = []
        for basis in q:
            dot = sum(a * b for a, b in zip(basis, residual))
            projections.append(dot)
            residual = [a - dot * b for a, b in zip(residual, basis)]
        length = math.sqrt(sum(x * x for x in residual))
        if length < 1e-8:
            return None
        r.append(projections + [length])
        q.append([x / length for x in residual])
    rhs = [sum(a * b for a, b in zip(basis, target)) for basis in q]
    solution = [0.0] * len(q)
    for i in reversed(range(len(q))):
        solution[i] = (rhs[i] - sum(r[j][i] * solution[j] for j in range(i + 1, len(q)))) / r[i][i]
    return [value / scale for value, scale in zip(solution, scales)]


def fit(observations, names, require_year=True):
    """Exact active-subset NNLS for at most five physically motivated terms.

    Model: Q = b_days*days + b_hours*hours + ...; all b >= 0.
    Day-normalized residuals are weighted by calendar days: (Q-fit)^2/days.
    """
    if require_year and (len(observations) < 12 or len({r["period"][5:] for r in observations}) < 12):
        return None
    target = [r["quantity"] / math.sqrt(r["days"]) for r in observations]
    best = (sum(y * y for y in target), {})
    for count in range(1, len(names) + 1):
        for subset in itertools.combinations(names, count):
            columns = [[r[name] / math.sqrt(r["days"]) for r in observations] for name in subset]
            coefficients = least_squares(columns, target)
            if coefficients is None or any(c < -1e-9 for c in coefficients):
                continue
            coefficients = [max(0.0, c) for c in coefficients]
            error = sum((y - sum(c * column[i] for c, column in zip(coefficients, columns))) ** 2 for i, y in enumerate(target))
            if error < best[0] - 1e-9:
                best = error, dict(zip(subset, coefficients))
    return best[1]


def predict(model, row):
    return sum(value * row[name] for name, value in model.items())


def diagnostics(training, names, model):
    total = sum(r["quantity"] for r in training)
    fitted = [predict(model, row) for row in training]
    leave_one_out = [predict(fit(training[:i] + training[i + 1:], names, require_year=False), row) for i, row in enumerate(training)]
    return {
        "baseline_wmape_percent": round(100 * sum(abs(r["quantity"] - p) for r, p in zip(training, fitted)) / total, 2) if total else None,
        "leave_one_out_wmape_percent": round(100 * sum(abs(r["quantity"] - p) for r, p in zip(training, leave_one_out)) / total, 2) if total else None,
        "baseline_zero_predictions": sum(r["quantity"] > 0 and p <= 1e-9 for r, p in zip(training, fitted)),
    }


def weather_basis(row, balance):
    if balance is None:
        return row
    # This is a monthly-mean temperature hinge, NOT a reconstructed daily HDD.
    return row | {"heating_degree_proxy": max(0.0, balance - row["mean_temperature_c"]) * row["days"]}


def select_model(training, names):
    """Choose heating onset using only leave-one-month-out baseline error.

    The standard recorded-HDD model remains a candidate. A monthly change-point
    candidate needs measured mean temperature for every baseline month.
    """
    balances = [None]
    if "hdd18" in names and all(r.get("mean_temperature_c") is not None for r in training):
        balances += [10, 12, 14, 16, 18]
    candidates = []
    for balance in balances:
        predictors = ["heating_degree_proxy" if name == "hdd18" and balance is not None else name for name in names]
        transformed = [weather_basis(row, balance) for row in training]
        model = fit(transformed, predictors)
        quality = diagnostics(transformed, predictors, model)
        candidates.append((quality["baseline_zero_predictions"], quality["leave_one_out_wmape_percent"] or 0, balance, model, quality))
    # A model that erases a known nonzero baseline month cannot win against a
    # candidate that represents every month; among eligible candidates use LOO.
    best = min(candidates, key=lambda item: (item[0] > 0, item[1]))
    return best[2], best[3], best[4]


def combined_index(metrics, required, prices):
    """Resource-cost index in explicit FIXED prices, never a physical EUI.

    Missing resource, prediction, unit, or reference price disables the whole
    aggregate. Different units/quantities are never added without conversion.
    """
    if not required or any(resource not in metrics or number(prices.get(resource)) in (None, 0) for resource in required):
        return None
    actual = expected = 0.0
    for resource in required:
        item = metrics[resource]
        if item.get("status") != "assessed" or item.get("unit") != UNITS.get(resource):
            return None
        price = float(prices[resource])
        if number(item.get("quantity")) is None or number(item.get("expected")) is None:
            return None
        if item["quantity"] == 0:
            return None
        actual += item["quantity"] * price
        expected += item["expected"] * price
    return round(100 * actual / expected, 2) if expected > 0 else None


class Archive:
    def __init__(self, path):
        self.sha256 = hashlib.sha256(Path(path).read_bytes()).hexdigest()
        with zipfile.ZipFile(path) as archive:
            def rows(name):
                return list(csv.DictReader(io.StringIO(archive.read("postcode_energy_synthetic/data/" + name).decode("utf-8-sig"))))
            self.branches = {r["branch_id"]: r for r in rows("registry/branches.csv")}
            self.weather = {(r["region_id"], r["month"]): r for r in rows("analytics/monthly_weather.csv")}
            self.attendance = {(r["branch_id"], r["month"]): r for r in rows("analytics/monthly_attendance.csv")}
            self.truth = rows("validation/anomaly_truth.csv")
            self.meters = {}
            for meter in rows("metering/meters.csv"):
                self.meters[meter["meter_id"]] = meter
            self.consumption = {}
            for row in rows("analytics/monthly_consumption.csv"):
                key = row["branch_id"], row["resource_id"], row["month"]
                self.consumption.setdefault(key, []).append(row)

    def observation(self, branch_id, resource, period):
        branch = self.branches[branch_id]
        rows = self.consumption.get((branch_id, resource, period), [])
        expected_meters = {m["meter_id"] for m in self.meters.values() if m["branch_id"] == branch_id and m["resource_id"] == resource and m["active"] == "1" and m["installed_on"][:7] <= period}
        if not expected_meters or {r["meter_id"] for r in rows} != expected_meters or len(rows) != len(expected_meters):
            return None, "incomplete_meter_set"
        if any(r["quality"] != "ok" or r["unit"] != UNITS.get(resource) or number(r["consumption"]) is None for r in rows):
            return None, "incomplete_quantity"
        year, month = map(int, period.split("-"))
        row = {"period": period, "quantity": sum(float(r["consumption"]) for r in rows), "days": calendar.monthrange(year, month)[1], "meters": sorted(expected_meters)}
        names = features(resource, branch["heating_type"])
        if not names:
            return None, "unknown_heating_or_resource"
        attendance = self.attendance.get((branch_id, period), {})
        weather = self.weather.get((branch["region_id"], period), {})
        row["mean_temperature_c"] = finite(weather.get("mean_temperature_c"))
        for name in names:
            if name == "days":
                continue
            value = number(attendance.get(name) if name in ("open_hours", "visitors") else weather.get(name))
            if value is None:
                return None, "missing_" + name
            row[name] = value
        return row, None


def assess(archive, branch_id, resource, period, baseline_year):
    result = {"branch_id": branch_id, "resource_id": resource, "period": period, "unit": UNITS.get(resource), "status": "insufficient_baseline"}
    if period <= f"{baseline_year}-12":
        return result | {"status": "not_after_baseline"}
    names = features(resource, archive.branches[branch_id]["heating_type"])
    training = []
    for month in range(1, 13):
        row, _ = archive.observation(branch_id, resource, f"{baseline_year}-{month:02}")
        if row is not None:
            training.append(row)
    current, reason = archive.observation(branch_id, resource, period)
    if current is None:
        return result | {"status": reason}
    result["quantity"] = current["quantity"]
    if len(training) != 12:
        return result
    if any(row["meters"] != current["meters"] for row in training):
        return result | {"status": "changed_meter_set"}
    # The loaded archive is immutable during a run. Include all baseline inputs
    # in the key so diagnostics remain correct if a test edits historical data.
    cache = archive.__dict__.setdefault("_baseline_models", {})
    fingerprint = tuple((r["period"], r["quantity"], r.get("mean_temperature_c"), *(r[name] for name in names)) for r in training)
    cache_key = branch_id, resource, baseline_year, fingerprint
    if cache_key not in cache:
        cache[cache_key] = select_model(training, names)
    balance, model, quality = cache[cache_key]
    if balance is not None and current.get("mean_temperature_c") is None:
        return result | {"status": "missing_mean_temperature_c"}
    expected = predict(model, weather_basis(current, balance))
    if expected <= 1e-9:
        return result | quality | {"status": "zero_baseline", "expected": 0.0}
    # Report, do not silently clamp, operating/weather inputs outside calibration.
    extrapolated = [name for name in names if name != "days" and not min(r[name] / r["days"] for r in training) - 1e-9 <= current[name] / current["days"] <= max(r[name] / r["days"] for r in training) + 1e-9]
    if balance is not None and not min(r["mean_temperature_c"] for r in training) <= current["mean_temperature_c"] <= max(r["mean_temperature_c"] for r in training):
        extrapolated.append("mean_temperature_c")
    status = "unstable_baseline" if quality["baseline_zero_predictions"] else "extrapolated" if extrapolated else "assessed"
    if current["quantity"] == 0:
        status = "confirmed_zero" if current.get("zero_confirmed") is True else "unconfirmed_zero"
    calculated = round(100 * current["quantity"] / expected, 2)
    result.update(quality)
    result.update(status=status, expected=round(expected, 6), index=calculated if status == "assessed" else None, diagnostic_index=calculated if status in ("extrapolated", "unstable_baseline") else None, coefficients={k: round(v, 8) for k, v in model.items()}, heating_balance_c=balance, weather_basis="recorded_hdd18" if balance is None else "monthly_mean_change_point", extrapolated=extrapolated)
    return result


def old_index(archive, branch_id, resource, period):
    if resource != "EL":
        return None
    row, _ = archive.observation(branch_id, resource, period)
    if row is None:
        return None
    month = int(period[5:])
    multiplier = 1.15 if month in (12, 1, 2) else 1.08 if month in (6, 7, 8) else 1
    return round(100 * row["quantity"] / (float(archive.branches[branch_id]["area_m2"]) * 8 * multiplier), 2)


def evaluate(archive, baseline_year, period):
    target_rows = []
    for branch_id, resource in sorted({(b, r) for b, r, p in archive.consumption if p == period}):
        row = assess(archive, branch_id, resource, period, baseline_year)
        branch = archive.branches[branch_id]
        row.update(heating_type=branch["heating_type"], old_electricity_index=old_index(archive, branch_id, resource, period))
        target_rows.append(row)
    # Only the next year, before the requested period, for diagnostics. No parameter
    # selection or threshold optimization based on this set or anomaly truth.
    truth_keys = {(r["branch_id"], r["resource_id"], r["month"]) for r in archive.truth}
    errors = {}
    for branch, resource, sample_period in sorted(archive.consumption):
        if not f"{baseline_year}-12" < sample_period < min(f"{baseline_year + 2}-01", period) or (branch, resource, sample_period) in truth_keys:
            continue
        row = assess(archive, branch, resource, sample_period, baseline_year)
        group = errors.setdefault(resource, {"assessed": 0, "excluded": 0, "absolute_error": 0, "quantity": 0})
        if row["status"] != "assessed":
            group["excluded"] += 1
            continue
        group["assessed"] += 1
        group["absolute_error"] += abs(row["quantity"] - row["expected"])
        group["quantity"] += row["quantity"]
    for value in errors.values():
        total, error = value.pop("quantity"), value.pop("absolute_error")
        value["wmape_percent"] = round(100 * error / total, 2) if total else None
    labeled = []
    for truth in archive.truth:
        row = assess(archive, truth["branch_id"], truth["resource_id"], truth["month"], baseline_year)
        # Both predicted and injected values are branch totals. Truth is per
        # meter: add the other meter quantities when comparing with its baseline.
        samples = archive.consumption[(truth["branch_id"], truth["resource_id"], truth["month"])]
        counterfactual = float(truth["baseline_volume"]) + sum(float(r["consumption"]) for r in samples if r["meter_id"] != truth["meter_id"])
        labeled.append({k: row.get(k) for k in ("branch_id", "resource_id", "period", "status", "quantity", "expected", "index")} | {"labeled_baseline": counterfactual, "flag_above_120": row.get("index", 0) > 120 if row["status"] == "assessed" else None})
    return {"method": "candidate-frozen-change-point-v2", "experimental": True, "archive_sha256": archive.sha256, "baseline_year": baseline_year, "period": period, "server_changed": False, "held_out_next_year_diagnostics": errors, "labeled_cases": labeled, "rows": target_rows}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--archive", type=Path, default=Path(__file__).resolve().parents[1] / "postcode_energy_synthetic.zip")
    parser.add_argument("--baseline-year", type=int, default=2024)
    parser.add_argument("--period", default="2026-10")
    parser.add_argument("--output", type=Path)
    parser.add_argument("--summary", action="store_true", help="write compact coverage, diagnostics, and electric-heating cases")
    args = parser.parse_args()
    if not 2000 <= args.baseline_year <= 2098:
        parser.error("baseline year must be between 2000 and 2098")
    try:
        year, month = map(int, args.period.split("-"))
        if len(args.period) != 7 or not 1 <= month <= 12 or not 2000 <= year <= 2099:
            raise ValueError()
    except ValueError:
        parser.error("period must be YYYY-MM")
    if args.period <= f"{args.baseline_year}-12":
        parser.error("evaluation period must be after the frozen baseline year")
    result = evaluate(Archive(args.archive), args.baseline_year, args.period)
    if args.summary:
        rows = result.pop("rows")
        result["coverage"] = dict(sorted(Counter(row["status"] for row in rows).items()))
        result["electric_heating_cases"] = [{k: row.get(k) for k in ("branch_id", "status", "old_electricity_index", "index", "diagnostic_index", "baseline_zero_predictions", "leave_one_out_wmape_percent", "heating_balance_c", "weather_basis")} for row in rows if row["resource_id"] == "EL" and row["heating_type"] == "electric"]
    text = json.dumps(result, ensure_ascii=False, indent=2, allow_nan=False) + "\n"
    if args.output:
        args.output.write_text(text, encoding="utf-8")
    else:
        print(text)


if __name__ == "__main__":
    main()
