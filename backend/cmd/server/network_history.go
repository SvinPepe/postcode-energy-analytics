package main

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/analytics"
)

var networkHistoryStart = time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)

const demoMonths = 12

type networkMonth struct {
	days, openDays, hours, visitors int
	temperature, hdd, cdd           float64
}

func networkClimate(region demoRegion, month time.Time) networkMonth {
	days := month.AddDate(0, 1, -1).Day()
	temperatures := [...]float64{-11, -9, -2, 7, 14, 20, 25, 22, 14, 7, -2, -9}
	// A smooth regional difference for the demo, using the proxy city's latitude.
	temperature := temperatures[month.Month()-1] + math.Round(55-region.cities[0].lat)*0.6
	return networkMonth{
		days: days, temperature: temperature,
		hdd: float64(days) * math.Max(0, 18-temperature),
		cdd: float64(days) * math.Max(0, temperature-22),
	}
}

func (m networkMonth) withAttendance(month time.Month, cityIndex, variant int, profile facilityProfile) networkMonth {
	hoursPerDay := [...]int{12, 12, 9, 10, 9, 10, 9, 10, 8, 9, 10, 12}
	m.openDays = m.days - m.days/7
	m.hours = m.days * hoursPerDay[month-1]
	switch profile.kind {
	case "warehouse", "sorting_center", "logistics_center":
		m.openDays = m.days
		m.hours += 5 * m.days
	case "ops":
		visitorsPerDay := [...]int{30, 34, 38, 35, 40, 29, 34, 28, 39, 36, 41, 46}
		m.visitors = m.days * (visitorsPerDay[month-1] + 3*cityIndex + variant)
	}
	return m
}

func seedNetworkWeather(ctx context.Context, tx *sql.Tx, region demoRegion) error {
	for _, start := range []time.Time{networkHistoryStart, networkStart} {
		for offset := 0; offset < demoMonths; offset++ {
			month := start.AddDate(0, offset, 0)
			m := networkClimate(region, month)
			if _, err := tx.ExecContext(ctx, `INSERT INTO monthly_weather
 (region_id,period,station_proxy,mean_temperature_c,hdd18,cdd22,source)
 VALUES ($1,$2,$3,$4,$5,$6,'synthetic_network') ON CONFLICT DO NOTHING`,
				region.id, month.Format("2006-01"), region.cities[0].name, m.temperature, m.hdd, m.cdd); err != nil {
				return fmt.Errorf("seed weather for %s: %w", region.id, err)
			}
		}
	}
	return nil
}

func seedFacilityHistory(ctx context.Context, tx *sql.Tx, id string, region demoRegion, cityIndex, variant int, area int64, profile facilityProfile) error {
	var synthetic bool
	if err := tx.QueryRowContext(ctx, `SELECT data_source='synthetic_network' FROM branches WHERE branch_id=$1`, id).Scan(&synthetic); err != nil || !synthetic {
		return err
	}
	var baseline [demoMonths]networkMonth
	for _, start := range []time.Time{networkHistoryStart, networkStart} {
		for offset := 0; offset < demoMonths; offset++ {
			month := start.AddDate(0, offset, 0)
			m := networkClimate(region, month).withAttendance(month.Month(), cityIndex, variant, profile)
			if start.Equal(networkHistoryStart) {
				baseline[offset] = m
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO monthly_attendance
 (branch_id,period,open_days,open_hours,visitors,source) VALUES ($1,$2,$3,$4,$5,'synthetic_network')
 ON CONFLICT DO NOTHING`, id, month.Format("2006-01"), m.openDays, m.hours, m.visitors); err != nil {
				return fmt.Errorf("seed attendance for %s: %w", id, err)
			}
		}
	}
	for _, resource := range demoResources {
		if err := seedFacilityMeterHistory(ctx, tx, id, resource, area, profile, cityIndex, variant, baseline); err != nil {
			return fmt.Errorf("seed history for %s/%s: %w", id, resource.id, err)
		}
	}
	return nil
}

func seedFacilityMeterHistory(ctx context.Context, tx *sql.Tx, branch string, resource demoResource, area int64, profile facilityProfile, cityIndex, variant int, baseline [demoMonths]networkMonth) error {
	october := baseline[time.October-1]
	electricity := analytics.ElectricityProfile(profile.kind, time.October).InexactFloat64() * float64(area)
	water := float64(profile.water + int64(cityIndex*3+variant+2))
	amount := decimal.NewFromInt(1000)
	values := []string{amount.String()}
	for i, m := range baseline {
		days := float64(m.days) / float64(october.days)
		hours := float64(m.hours) / float64(october.hours)
		var usage float64
		switch resource.id {
		case "EL":
			usage = electricity * (0.50*days + 0.50*hours + 0.0025*m.cdd)
		case "water":
			usage = water * (0.80*days + 0.20*hours)
		case "HEAT", "GAS":
			usage = float64(area) * 0.008 * (0.05*days + 0.95*m.hdd/october.hdd)
			if resource.id == "GAS" {
				usage *= 115
			}
		}
		// Small, repeatable variation keeps the baseline from being a perfect fit.
		usage *= 1 + float64((i*7+cityIndex*3+variant*2)%5-2)/100
		amount = amount.Add(decimal.NewFromFloat(usage).Round(3))
		values = append(values, amount.String())
	}

	// Backfill only the original synthetic meter with its untouched opening.
	// A reset after the 2024 series keeps the separate 2025–26 series intact.
	_, err := tx.ExecContext(ctx, `WITH eligible AS (
 SELECT m.meter_id
 FROM meters m JOIN readings opening USING (meter_id)
 WHERE m.meter_id=$1 AND m.branch_id=$2 AND m.resource_id=$3 AND m.unit=$4
   AND opening.reading_date=$5 AND opening.value=1000
   AND NOT EXISTS (SELECT 1 FROM readings r WHERE r.meter_id=m.meter_id AND r.reading_date<$5)
   AND NOT EXISTS (SELECT 1 FROM meter_events e WHERE e.meter_id=m.meter_id AND e.event_date=$5)
   AND NOT EXISTS (SELECT 1 FROM reading_revisions r WHERE r.meter_id=m.meter_id AND r.reading_date<=$5)
 ), inserted AS (
 INSERT INTO readings(meter_id,reading_date,value)
 SELECT meter_id, ($6::date + (n-1)*interval '1 month' - interval '1 day')::date, value::numeric
 FROM eligible CROSS JOIN unnest($7::text[]) WITH ORDINALITY AS series(value,n)
 UNION ALL
 SELECT meter_id, ($6::date + interval '1 year')::date, 0 FROM eligible
 RETURNING meter_id,reading_date
 )
 INSERT INTO meter_events(meter_id,event_date,kind,previous_final)
 SELECT meter_id,reading_date,'reset',$8::numeric
 FROM inserted WHERE reading_date=($6::date + interval '1 year')::date`,
		branch+"-"+resource.id, branch, resource.id, resource.unit, networkStart.AddDate(0, 0, -1).Format(time.DateOnly),
		networkHistoryStart.Format(time.DateOnly), values, amount.String())
	return err
}
