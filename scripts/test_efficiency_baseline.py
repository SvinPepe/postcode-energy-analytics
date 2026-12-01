import calendar
import copy
import unittest
from unittest.mock import patch

from efficiency_baseline import Archive, assess, combined_index, features, fit


def fixture():
    archive = object.__new__(Archive)
    archive.branches = {"branch": {"heating_type": "electric", "area_m2": "100", "region_id": "region"}}
    archive.meters = {"meter": {"meter_id": "meter", "branch_id": "branch", "resource_id": "EL", "active": "1", "installed_on": "2023-01-01"}}
    archive.weather, archive.attendance, archive.consumption = {}, {}, {}
    for year in (2024, 2025, 2026):
        for month in range(1, 13):
            period = f"{year}-{month:02}"
            days = calendar.monthrange(year, month)[1]
            hdd = [800, 700, 500, 300, 100, 0, 0, 0, 100, 300, 500, 700][month - 1]
            cdd = 50 if month == 7 else 10 if month == 8 else 0
            hours, visitors = 100 + month * 3 + month % 2 * 10, 1000 + month * 47 % 300
            archive.weather["region", period] = {"hdd18": str(hdd), "cdd22": str(cdd)}
            archive.attendance["branch", period] = {"open_hours": str(hours), "visitors": str(visitors)}
            quantity = 4 * days + 3 * hdd + 2 * hours + .2 * visitors + .5 * cdd
            archive.consumption["branch", "EL", period] = [{"meter_id": "meter", "unit": "kWh", "quality": "ok", "consumption": str(quantity)}]
    return archive


class EfficiencyTests(unittest.TestCase):
    def test_change_point_retains_summer_load_and_is_frozen_after_training(self):
        archive = fixture()
        temperatures = [-8, -6, -2, 5, 12, 18, 23, 21, 14, 7, 0, -5]
        for (region, period), weather in archive.weather.items():
            year, month = map(int, period.split('-'))
            days = calendar.monthrange(year, month)[1]
            temperature = temperatures[month - 1]
            weather.update(mean_temperature_c=str(temperature), hdd18=str(max(0, 18 - temperature) * days), cdd22=str(max(0, temperature - 22) * days))
            attendance = archive.attendance['branch', period]
            quantity = 4 * days + 2 * float(attendance['open_hours']) + .2 * float(attendance['visitors']) + 3 * max(0, 16 - temperature) * days + .5 * float(weather['cdd22'])
            archive.consumption['branch', 'EL', period][0]['consumption'] = str(quantity)
        winter = assess(archive, 'branch', 'EL', '2025-01', 2024)
        summer = assess(archive, 'branch', 'EL', '2025-07', 2024)
        self.assertEqual(winter['heating_balance_c'], 16)
        self.assertEqual(winter['index'], 100)
        self.assertEqual(summer['index'], 100)
        self.assertGreater(summer['expected'], 0)
        self.assertEqual(summer['baseline_zero_predictions'], 0)
        archive.consumption['branch', 'EL', '2025-01'][0]['consumption'] = str(winter['quantity'] * 2)
        changed = assess(archive, 'branch', 'EL', '2025-01', 2024)
        self.assertEqual(changed['heating_balance_c'], 16)
        self.assertEqual(changed['expected'], winter['expected'])
        self.assertEqual(changed['index'], 200)

    def test_changed_baseline_invalidates_the_cached_model(self):
        archive = fixture()
        original = assess(archive, 'branch', 'EL', '2025-01', 2024)
        for (branch, resource, period), rows in archive.consumption.items():
            if period.startswith('2024-'):
                rows[0]['consumption'] = str(float(rows[0]['consumption']) * 2)
        changed = assess(archive, 'branch', 'EL', '2025-01', 2024)
        self.assertAlmostEqual(changed['expected'], original['expected'] * 2, places=5)
        self.assertEqual(changed['index'], 50)

    def test_electric_heating_is_predicted_from_its_own_weather_history(self):
        archive = fixture()
        winter = assess(archive, "branch", "EL", "2025-01", 2024)
        self.assertEqual(winter["status"], "assessed")
        self.assertAlmostEqual(winter["index"], 100, places=2)
        self.assertAlmostEqual(winter["coefficients"]["hdd18"], 3, places=5)
        self.assertNotIn("hdd18", features("EL", "district_heat"))

    def test_current_and_future_consumption_never_train_the_baseline(self):
        archive = fixture()
        original = assess(archive, "branch", "EL", "2025-01", 2024)
        for (branch, resource, period), rows in archive.consumption.items():
            if period >= "2025-01":
                rows[0]["consumption"] = str(float(rows[0]["consumption"]) * 2)
        changed = assess(archive, "branch", "EL", "2025-01", 2024)
        self.assertEqual(original["expected"], changed["expected"])
        self.assertEqual(changed["index"], 200)

    def test_missing_month_and_changed_meter_set_disable_assessment(self):
        archive = fixture()
        del archive.consumption["branch", "EL", "2024-02"]
        self.assertEqual(assess(archive, "branch", "EL", "2025-01", 2024)["status"], "insufficient_baseline")
        archive = fixture()
        archive.meters["new"] = dict(archive.meters["meter"], meter_id="new", installed_on="2025-01-01")
        archive.consumption["branch", "EL", "2025-01"].append(dict(archive.consumption["branch", "EL", "2025-01"][0], meter_id="new"))
        self.assertEqual(assess(archive, "branch", "EL", "2025-01", 2024)["status"], "changed_meter_set")

    def test_zero_is_valid_but_missing_weather_and_extrapolation_are_explicit(self):
        archive = fixture()
        archive.consumption["branch", "EL", "2025-01"][0]["consumption"] = "0"
        zero = assess(archive, "branch", "EL", "2025-01", 2024)
        self.assertIsNone(zero["index"])
        self.assertEqual(zero["quantity"], 0)
        self.assertEqual(zero["status"], "unconfirmed_zero")
        del archive.weather["region", "2025-01"]["hdd18"]
        self.assertEqual(assess(archive, "branch", "EL", "2025-01", 2024)["status"], "missing_hdd18")
        archive.consumption['branch', 'EL', '2025-01'][0]['consumption'] = '100'
        archive.weather["region", "2025-01"]["hdd18"] = "2000"
        self.assertEqual(assess(archive, "branch", "EL", "2025-01", 2024)["status"], "extrapolated")

    def test_fixed_price_aggregate_requires_every_resource_and_unit(self):
        metrics = {"EL": {"status": "assessed", "quantity": 100, "expected": 100, "unit": "kWh"}, "WATER": {"status": "assessed", "quantity": 10, "expected": 10, "unit": "m3"}}
        self.assertEqual(combined_index(metrics, ["EL", "WATER"], {"EL": 1, "WATER": 10}), 100)
        self.assertIsNone(combined_index(metrics, ["EL", "WATER"], {"EL": 1}))
        self.assertIsNone(combined_index(metrics, ["EL", "HEAT"], {"EL": 1, "HEAT": 1}))
        invalid = copy.deepcopy(metrics)
        invalid["WATER"]["unit"] = "kWh"
        self.assertIsNone(combined_index(invalid, ["EL", "WATER"], {"EL": 1, "WATER": 1}))
        metrics["WATER"]["status"] = "extrapolated"
        self.assertIsNone(combined_index(metrics, ["EL", "WATER"], {"EL": 1, "WATER": 1}))
        metrics['WATER'].update(status='assessed', quantity=0)
        self.assertIsNone(combined_index(metrics, ['EL', 'WATER'], {'EL': 1, 'WATER': 1}))

    def test_seasonal_coverage_is_required(self):
        observations = [{"period": "2024-01", "days": 31, "quantity": 10}] * 12
        self.assertIsNone(fit(observations, ["days"]))

    def test_model_that_erases_known_summer_load_cannot_enter_ranking(self):
        archive = fixture()
        with patch('efficiency_baseline.fit', return_value={"hdd18": 1}):
            result = assess(archive, "branch", "EL", "2025-01", 2024)
        self.assertEqual(result["status"], "unstable_baseline")
        self.assertGreater(result["baseline_zero_predictions"], 0)


if __name__ == "__main__":
    unittest.main()
