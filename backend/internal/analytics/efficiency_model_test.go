package analytics

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func efficiencyNumber(v float64) *float64 { return &v }

func efficiencyHistory() []efficiencyObservation {
	temperatures := []float64{-8, -6, -2, 5, 12, 18, 23, 21, 14, 7, 0, -5}
	result := []efficiencyObservation{}
	for i, temperature := range temperatures {
		month := time.Date(2024, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC)
		days := float64(month.AddDate(0, 1, -1).Day())
		hours, visitors := float64(103+i*3+(i%2)*10), float64(1000+(i*47)%300)
		hdd, cdd := math.Max(0, 18-temperature)*days, math.Max(0, temperature-22)*days
		quantity := 4*days + 2*hours + .2*visitors + 3*math.Max(0, 16-temperature)*days + .5*cdd
		result = append(result, efficiencyObservation{BranchID: "branch", ResourceID: "EL", Unit: "kWh", Period: month.Format("2006-01"), Coverage: "complete", Meters: []string{"meter"}, Quantity: efficiencyNumber(quantity), Hours: efficiencyNumber(hours), Visitors: efficiencyNumber(visitors), HDD: efficiencyNumber(hdd), CDD: efficiencyNumber(cdd), Mean: efficiencyNumber(temperature)})
	}
	return result
}

func TestEfficiencyFrozenChangePointAndSummerLoad(t *testing.T) {
	history := efficiencyHistory()
	model, err := fitEfficiencyModel(history, "electric")
	if err != nil || model.balance == nil || *model.balance != 16 {
		t.Fatalf("change point: model=%+v err=%v", model, err)
	}
	for _, i := range []int{0, 6} {
		current := history[i]
		current.Period = "2025-" + current.Period[5:]
		estimate, err := model.estimate(current)
		if err != nil || estimate.Status != "assessed" || estimate.Index == nil || *estimate.Index != 100 || estimate.Expected <= 0 {
			t.Fatalf("month %d: %+v, %v", i, estimate, err)
		}
		current.Quantity = efficiencyNumber(*current.Quantity * 2)
		changed, err := model.estimate(current)
		if err != nil || changed.Index == nil || *changed.Index != 200 || changed.Expected != estimate.Expected {
			t.Fatalf("current consumption changed baseline: %+v %v", changed, err)
		}
	}
	current := efficiencyHistory()[0]
	current.Period = "2025-01"
	before, _ := model.estimate(current)
	for i := range history {
		*history[i].Quantity *= 10
		*history[i].Hours = 0
		history[i].Meters[0] = "changed-by-caller"
	}
	after, err := model.estimate(current)
	if err != nil || before.Expected != after.Expected {
		t.Fatalf("fitted model retained mutable caller data: %+v %v", after, err)
	}
}

func TestEfficiencyRejectsMixedIncompleteAndInvalidInputs(t *testing.T) {
	for _, change := range []func([]efficiencyObservation){
		func(h []efficiencyObservation) { h[0].BranchID = "foreign" },
		func(h []efficiencyObservation) { h[0].ResourceID = "water" },
		func(h []efficiencyObservation) { h[0].Unit = "м³" },
		func(h []efficiencyObservation) { h[0].Period = h[1].Period },
		func(h []efficiencyObservation) { h[0].Coverage = "missing_reading" },
		func(h []efficiencyObservation) { h[0].Quantity = nil },
		func(h []efficiencyObservation) { h[0].Quantity = efficiencyNumber(math.NaN()) },
		func(h []efficiencyObservation) { h[0].Meters = []string{"replacement"} },
		func(h []efficiencyObservation) { h[0].Meters = []string{"meter", "meter"} },
	} {
		history := efficiencyHistory()
		change(history)
		if _, err := fitEfficiencyModel(history, "electric"); err == nil {
			t.Fatal("accepted incompatible baseline")
		}
	}
	if _, err := fitEfficiencyModel(efficiencyHistory()[:11], "electric"); err == nil {
		t.Fatal("accepted incomplete year")
	}
	if _, err := fitEfficiencyModel(efficiencyHistory(), "unknown"); err == nil {
		t.Fatal("accepted unknown heating")
	}
	model, _ := fitEfficiencyModel(efficiencyHistory(), "electric")
	for _, change := range []func(*efficiencyObservation){
		func(r *efficiencyObservation) { r.BranchID = "foreign" },
		func(r *efficiencyObservation) { r.Period = "2024-01" },
		func(r *efficiencyObservation) { r.Meters = []string{"replacement"} },
		func(r *efficiencyObservation) { r.Mean = nil },
	} {
		row := efficiencyHistory()[0]
		row.Period = "2025-01"
		change(&row)
		if _, err := model.estimate(row); err == nil {
			t.Fatal("accepted incompatible current observation")
		}
	}
	row := efficiencyHistory()[0]
	row.Period, row.Quantity = "2025-01", efficiencyNumber(0)
	zero, err := model.estimate(row)
	if err != nil || zero.Index != nil || zero.Status != "unconfirmed_zero" {
		t.Fatalf("unconfirmed zero entered ranking: %+v %v", zero, err)
	}
	row.ZeroConfirmed = true
	confirmed, err := model.estimate(row)
	if err != nil || confirmed.Index != nil || confirmed.Status != "confirmed_zero" {
		t.Fatalf("confirmed zero lost its explicit status: %+v %v", confirmed, err)
	}
	row.ZeroConfirmed, row.Quantity = false, efficiencyNumber(100)
	row.HDD = efficiencyNumber(100000)
	extrapolated, err := model.estimate(row)
	if err != nil || extrapolated.Status != "extrapolated" {
		t.Fatalf("unmarked extrapolation: %+v %v", extrapolated, err)
	}
}

func TestEfficiencyArchiveParity(t *testing.T) {
	observations, heating := readEfficiencyArchive(t)
	// Independent Python prototype values, frozen baseline 2024. Includes all
	// 12 labeled events and four electric-heating cases from issue #30.
	cases := []struct {
		branch, resource, period, status string
		index                            float64
	}{
		{"OPS-47-002", "EL", "2025-12", "assessed", 160.80},
		{"OPS-47-005", "EL", "2026-10", "assessed", 128.03},
		{"OPS-47-006", "HEAT", "2026-02", "assessed", 167.26},
		{"OPS-47-007", "WATER", "2025-06", "assessed", 269.53},
		{"OPS-23-002", "EL", "2025-08", "assessed", 172.01},
		{"OPS-23-005", "WATER", "2026-08", "assessed", 287.95},
		{"OPS-23-009", "GAS", "2026-01", "assessed", 178.87},
		{"OPS-23-011", "GAS", "2025-02", "assessed", 157.77},
		{"OPS-24-001", "HEAT", "2025-12", "assessed", 163.00},
		{"OPS-24-004", "WATER", "2025-03", "assessed", 261.02},
		{"OPS-24-007", "EL", "2026-07", "assessed", 180.59},
		{"OPS-24-012", "EL", "2026-09", "assessed", 195.09},
		{"OPS-24-011", "EL", "2026-10", "assessed", 102.56},
		{"OPS-24-012", "EL", "2026-10", "assessed", 104.17},
		{"OPS-47-011", "EL", "2026-10", "assessed", 109.47},
		{"OPS-47-012", "EL", "2026-10", "extrapolated", 103.23},
	}
	for _, tc := range cases {
		t.Run(tc.branch+"/"+tc.resource+"/"+tc.period, func(t *testing.T) {
			history := []efficiencyObservation{}
			for month := 1; month <= 12; month++ {
				history = append(history, *observations[tc.branch+"/"+tc.resource+"/"+fmt.Sprintf("2024-%02d", month)])
			}
			model, err := fitEfficiencyModel(history, heating[tc.branch])
			if err != nil {
				t.Fatal(err)
			}
			estimate, err := model.estimate(*observations[tc.branch+"/"+tc.resource+"/"+tc.period])
			value := estimate.Index
			if estimate.Status != "assessed" {
				if estimate.Index != nil {
					t.Fatal("non-assessed estimate entered ranking")
				}
				value = estimate.DiagnosticIndex
			}
			if err != nil || estimate.Status != tc.status || value == nil || math.Abs(*value-tc.index) > .011 {
				t.Fatalf("expected %s %.2f, got %+v (%v)", tc.status, tc.index, estimate, err)
			}
		})
	}
}

func readEfficiencyArchive(t *testing.T) (map[string]*efficiencyObservation, map[string]string) {
	t.Helper()
	path := os.Getenv("REPLAY_ZIP")
	if path == "" {
		path = "../../../postcode_energy_synthetic.zip"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("archive for #30 parity check: %v", err)
	}
	hash := sha256.Sum256(raw)
	if hex.EncodeToString(hash[:]) != "58013e852f824820320d5749711c31ea7c655bfc1250ca8d786bfe3089b53dc2" {
		t.Fatal("archive changed; review and regenerate the independent baseline report")
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	read := func(name string) []map[string]string {
		for _, file := range archive.File {
			if file.Name != "postcode_energy_synthetic/data/"+name {
				continue
			}
			source, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()
			reader := csv.NewReader(source)
			header, err := reader.Read()
			if err != nil {
				t.Fatal(err)
			}
			result := []map[string]string{}
			for {
				values, err := reader.Read()
				if err == io.EOF {
					return result
				}
				if err != nil {
					t.Fatal(err)
				}
				row := map[string]string{}
				for i, field := range header {
					row[strings.TrimPrefix(field, "\ufeff")] = values[i]
				}
				result = append(result, row)
			}
		}
		t.Fatalf("missing archive table %s", name)
		return nil
	}
	float := func(value string) *float64 {
		if value == "" {
			return nil
		}
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			t.Fatal(err)
		}
		return &number
	}
	regions, heating := map[string]string{}, map[string]string{}
	for _, row := range read("registry/branches.csv") {
		regions[row["branch_id"]], heating[row["branch_id"]] = row["region_id"], row["heating_type"]
	}
	attendance, weather := map[string]map[string]string{}, map[string]map[string]string{}
	for _, row := range read("analytics/monthly_attendance.csv") {
		attendance[row["branch_id"]+"/"+row["month"]] = row
	}
	for _, row := range read("analytics/monthly_weather.csv") {
		weather[row["region_id"]+"/"+row["month"]] = row
	}
	observations := map[string]*efficiencyObservation{}
	for _, row := range read("analytics/monthly_consumption.csv") {
		branch, resource, period := row["branch_id"], row["resource_id"], row["month"]
		key := branch + "/" + resource + "/" + period
		current := observations[key]
		if current == nil {
			visits, climate := attendance[branch+"/"+period], weather[regions[branch]+"/"+period]
			current = &efficiencyObservation{BranchID: branch, ResourceID: resource, Unit: row["unit"], Period: period, Coverage: "complete", Quantity: efficiencyNumber(0), Hours: float(visits["open_hours"]), Visitors: float(visits["visitors"]), HDD: float(climate["hdd18"]), CDD: float(climate["cdd22"]), Mean: float(climate["mean_temperature_c"])}
			observations[key] = current
		}
		if row["quality"] != "ok" {
			t.Fatal("reference contains incomplete consumption")
		}
		*current.Quantity += *float(row["consumption"])
		current.Meters = append(current.Meters, row["meter_id"])
	}
	return observations, heating
}
