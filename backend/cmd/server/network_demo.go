package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/fastschema/fastschema/db"
	"github.com/fastschema/fastschema/fs"
	"github.com/shopspring/decimal"
	"postcode.energy/backend/internal/analytics"
	"postcode.energy/backend/internal/migrate"
)

const networkBranch = "NET-66-EKB-SORT-01"
const networkCategory = "Демо · расширенная сеть"

type demoCity struct {
	code, name string
	lat, lon   float64
}

type demoRegion struct {
	id, name, zone string
	expand         bool
	cities         []demoCity
}

var demoRegions = []demoRegion{
	{"77", "Москва", "Europe/Moscow", false, []demoCity{{"MOW", "Москва", 55.7558, 37.6176}}},
	{"47", "Ленинградская область", "Europe/Moscow", false, []demoCity{
		{"MUR", "Мурино", 60.047, 30.447}, {"KUD", "Кудрово", 59.907, 30.515},
		{"VSE", "Всеволожск", 60.022, 30.644}, {"GAT", "Гатчина", 59.568, 30.128},
		{"TOS", "Тосно", 59.541, 30.878}, {"LUG", "Луга", 58.737, 29.846},
		{"KIN", "Кингисепп", 59.373, 28.612}, {"VOL", "Волхов", 59.925, 32.341},
		{"ROP", "Ропша", 59.727, 29.859}, {"SIA", "Сяськелево", 59.571, 29.904},
		{"PAS", "Паша", 60.388, 33.046}, {"VYN", "Вындин Остров", 59.967, 32.472},
	}},
	{"23", "Краснодарский край", "Europe/Moscow", false, []demoCity{
		{"KRR", "Краснодар", 45.035, 38.975}, {"UST", "Усть-Лабинск", 45.213, 39.692},
		{"KOR", "Кореновск", 45.468, 39.459}, {"KRO", "Кропоткин", 45.437, 40.575},
		{"BEL", "Белореченск", 44.765, 39.873}, {"DIN", "Динская", 45.216, 39.226},
		{"PLA", "Пластуновская", 45.294, 39.263}, {"STA", "Старокорсунская", 45.054, 39.318},
		{"NOV", "Новотитаровская", 45.237, 38.981},
	}},
	{"24", "Красноярский край", "Asia/Krasnoyarsk", false, []demoCity{
		{"KRS", "Красноярск", 56.010, 92.853}, {"ACH", "Ачинск", 56.269, 90.495},
		{"KAN", "Канск", 56.204, 95.707}, {"DIV", "Дивногорск", 55.959, 92.380},
		{"SOS", "Сосновоборск", 56.121, 93.339}, {"ESA", "Есаулово", 56.034, 93.302},
		{"OVS", "Овсянка", 55.956, 92.551}, {"TAS", "Таскино", 56.250, 92.784},
		{"ARE", "Арейское", 56.139, 92.425},
	}},
	{"16", "Республика Татарстан", "Europe/Moscow", true, []demoCity{
		{"KZN", "Казань", 55.797, 49.125}, {"NCH", "Набережные Челны", 55.743, 52.400}, {"ALM", "Альметьевск", 54.902, 52.297},
	}},
	{"25", "Приморский край", "Asia/Vladivostok", true, []demoCity{
		{"VVO", "Владивосток", 43.116, 131.882}, {"USS", "Уссурийск", 43.801, 131.952}, {"NAH", "Находка", 42.815, 132.881},
	}},
	{"52", "Нижегородская область", "Europe/Moscow", true, []demoCity{
		{"NNV", "Нижний Новгород", 56.327, 44.002}, {"DZR", "Дзержинск", 56.238, 43.461}, {"ARZ", "Арзамас", 55.397, 43.840},
	}},
	{"54", "Новосибирская область", "Asia/Novosibirsk", true, []demoCity{
		{"NSK", "Новосибирск", 55.030, 82.920}, {"BER", "Бердск", 54.758, 83.108}, {"ISK", "Искитим", 54.642, 83.306},
	}},
	{"59", "Пермский край", "Asia/Yekaterinburg", true, []demoCity{
		{"PER", "Пермь", 58.010, 56.250}, {"BZR", "Березники", 59.407, 56.806}, {"SOL", "Соликамск", 59.642, 56.773},
	}},
	{"61", "Ростовская область", "Europe/Moscow", true, []demoCity{
		{"ROV", "Ростов-на-Дону", 47.223, 39.720}, {"TAG", "Таганрог", 47.234, 38.897}, {"NCH", "Новочеркасск", 47.423, 40.094},
	}},
	{"63", "Самарская область", "Europe/Samara", true, []demoCity{
		{"SAM", "Самара", 53.203, 50.160}, {"TLT", "Тольятти", 53.508, 49.420}, {"SYZ", "Сызрань", 53.156, 48.474},
	}},
	{"66", "Свердловская область", "Asia/Yekaterinburg", true, []demoCity{
		{"EKB", "Екатеринбург", 56.839, 60.605}, {"NTG", "Нижний Тагил", 57.910, 59.982}, {"KAM", "Каменск-Уральский", 56.415, 61.918},
	}},
}

type facilityProfile struct {
	kind, code, title string
	area, water       int64
}

var facilityProfiles = []facilityProfile{
	{"ops", "OPS", "ОПС", 140, 22}, {"office", "OFF", "Офис", 520, 74},
	{"warehouse", "WH", "Склад", 1400, 32}, {"sorting_center", "SORT", "Сортировочный центр", 2300, 110},
	{"logistics_center", "LOG", "Логистический центр", 3200, 145},
}

type demoResource struct {
	id, unit string
	rate     int64
}

var demoResources = []demoResource{{"EL", "kWh", 690}, {"HEAT", "Gcal", 224000}, {"GAS", "м³", 820}, {"water", "м³", 4800}}
var networkStart = time.Date(2025, time.November, 1, 0, 0, 0, 0, time.UTC)

func demoRatingPrices() []analytics.RatingPrice {
	prices := make([]analytics.RatingPrice, 0, len(demoResources))
	for _, resource := range demoResources {
		prices = append(prices, analytics.RatingPrice{
			ResourceID: resource.id, Unit: resource.unit, Rate: decimal.New(resource.rate, -2).StringFixed(2),
		})
	}
	return prices
}

func seedNetwork(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO registry_roles(role_id,name) VALUES
 ('federal_manager','Федеральный менеджер'),('city_manager','Городской менеджер') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	for _, p := range facilityProfiles {
		if _, err := tx.ExecContext(ctx, `INSERT INTO branch_types(type_id,name) VALUES($1,$2) ON CONFLICT DO NOTHING`, p.kind, p.title); err != nil {
			return err
		}
	}
	for i, region := range demoRegions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO regions(region_id,name,climate_proxy,timezone) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
			region.id, region.name, region.cities[0].name, region.zone); err != nil {
			return err
		}
		if region.expand {
			if err := seedNetworkWeather(ctx, tx, region); err != nil {
				return err
			}
			for _, resource := range demoResources {
				id := "NET-" + region.id + "-" + resource.id
				rate := decimal.New(resource.rate+int64(i)*7, -2).String()
				if _, err := tx.ExecContext(ctx, `INSERT INTO tariffs(tariff_id,region_id,resource_id,unit,consumer_category,includes_vat,valid_from,valid_until,rate,source)
 VALUES($1,$2,$3,$4,$5,false,'2025-11-01','2027-01-01',$6,'synthetic') ON CONFLICT (tariff_id) DO NOTHING`,
					id, region.id, resource.id, resource.unit, networkCategory, rate); err != nil {
					return err
				}
			}
		}
		for j, city := range region.cities {
			cityID := region.id + "-" + strings.ToLower(city.code)
			if _, err := tx.ExecContext(ctx, `INSERT INTO localities(city_id,region_id,name,latitude,longitude) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
				cityID, region.id, city.name, city.lat, city.lon); err != nil {
				return err
			}
			if !region.expand {
				continue
			}
			for k, profile := range facilityProfiles {
				for n := 1; n <= 2; n++ {
					if err := seedFacility(ctx, tx, region, city, cityID, profile, j, k, n); err != nil {
						return err
					}
				}
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE branches b SET city_id=c.city_id,
 latitude=c.latitude+(hashtext(b.branch_id)%13)*0.001, longitude=c.longitude+(hashtext(b.branch_id)%17)*0.001,
 data_source='synthetic_archive'
 FROM branch_details d JOIN localities c ON c.name=d.locality
 WHERE d.branch_id=b.branch_id AND c.region_id=b.region_id AND b.branch_id LIKE 'OPS-%' AND b.data_source=''`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE branches b SET city_id=c.city_id,
 latitude=c.latitude+(hashtext(b.branch_id)%13)*0.001, longitude=c.longitude+(hashtext(b.branch_id)%17)*0.001,
 data_source='synthetic_demo'
 FROM localities c WHERE c.city_id='77-mow' AND b.region_id=c.region_id AND b.data_source=''
 AND b.branch_id IN ('branch-a','branch-b','branch-peer-1','branch-peer-2','branch-peer-3')`)
	return err
}

func seedFacility(ctx context.Context, tx *sql.Tx, region demoRegion, city demoCity, cityID string, profile facilityProfile, cityIndex, typeIndex, variant int) error {
	id := fmt.Sprintf("NET-%s-%s-%s-%02d", region.id, city.code, profile.code, variant)
	name := fmt.Sprintf("%s %s · %02d", profile.title, city.name, variant)
	area := profile.area + int64(cityIndex*17+variant*31)
	lat := city.lat + float64(typeIndex-2)*0.011
	lon := city.lon + float64(2*variant-3)*0.017 + float64(typeIndex-2)*0.003
	created, err := tx.ExecContext(ctx, `INSERT INTO branches(branch_id,name,region_id,area_m2,consumer_category,city_id,latitude,longitude,data_source)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,'synthetic_network') ON CONFLICT (branch_id) DO NOTHING`, id, name, region.id, area, networkCategory, cityID, lat, lon)
	if err != nil {
		return err
	}
	inserted, err := created.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		return seedFacilityHistory(ctx, tx, id, region, cityIndex, variant, area, profile)
	}
	heating := "district_heat"
	if variant == 2 && profile.kind != "ops" {
		heating = "gas"
	}
	address := fmt.Sprintf("%s, демонстрационный адрес %d", city.name, 10+typeIndex*2+variant)
	if _, err := tx.ExecContext(ctx, `INSERT INTO branch_details(branch_id,locality,type_id,address,floors,staff_count,timezone,heating_type)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, city.name, profile.kind, address, 1+typeIndex%2, 4+typeIndex*7, region.zone, heating); err != nil {
		return err
	}
	resources := []demoResource{demoResources[0]}
	if heating == "gas" {
		resources = append(resources, demoResources[2])
	} else {
		resources = append(resources, demoResources[1])
	}
	if profile.kind != "warehouse" || variant == 1 {
		resources = append(resources, demoResources[3])
	}
	for _, resource := range resources {
		if err := seedFacilityMeter(ctx, tx, id, region.id, cityIndex, variant, area, profile, resource); err != nil {
			return err
		}
	}
	return seedFacilityHistory(ctx, tx, id, region, cityIndex, variant, area, profile)
}

func seedFacilityMeter(ctx context.Context, tx *sql.Tx, id, regionID string, cityIndex, variant int, area int64, profile facilityProfile, resource demoResource) error {
	meter := id + "-" + resource.id
	if _, err := tx.ExecContext(ctx, `INSERT INTO meters(meter_id,branch_id,resource_id,unit) VALUES($1,$2,$3,$4)`, meter, id, resource.id, resource.unit); err != nil {
		return err
	}
	amount := decimal.NewFromInt(1000)
	if _, err := tx.ExecContext(ctx, `INSERT INTO readings(meter_id,reading_date,value) VALUES($1,$2,$3)`,
		meter, networkStart.AddDate(0, 0, -1), amount.String()); err != nil {
		return err
	}
	for n := 0; n < 12; n++ {
		month := networkStart.AddDate(0, n, 0)
		if n == 11 && id == "NET-66-NTG-OFF-02" && resource.id == "EL" {
			continue
		}
		var volume decimal.Decimal
		switch resource.id {
		case "EL":
			percent := 89 + (cityIndex*9+variant*7+n*3)%18
			if regionID == "66" && profile.kind == "logistics_center" && n >= 10 {
				percent = 129 + cityIndex*3 + variant
			}
			if id == networkBranch && n >= 10 {
				percent = 155 + (n-10)*8
			}
			if id == "NET-16-KZN-OPS-02" && n == 11 {
				percent = 0
			}
			volume = analytics.ElectricityProfile(profile.kind, month.Month()).Mul(decimal.NewFromInt(area)).Mul(decimal.New(int64(percent), -2))
		case "water":
			volume = decimal.NewFromInt(profile.water + int64(cityIndex*3+variant+n%5))
		case "HEAT", "GAS":
			heating := int64(0)
			switch month.Month() {
			case time.December, time.January, time.February:
				heating = 22
			case time.November, time.March:
				heating = 15
			case time.April, time.October:
				heating = 8
			}
			volume = decimal.New(area*heating, -3)
			if resource.id == "GAS" {
				volume = volume.Mul(decimal.NewFromInt(115))
			}
		}
		amount = amount.Add(volume.Round(3))
		if _, err := tx.ExecContext(ctx, `INSERT INTO readings(meter_id,reading_date,value) VALUES($1,$2,$3)`,
			meter, month.AddDate(0, 1, -1), amount.String()); err != nil {
			return err
		}
	}
	return nil
}

func seedNetworkAccounts(ctx context.Context, client db.Client) error {
	tx, err := client.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(ctx, migrate.WriteLock); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO energy, public"); err != nil {
		return err
	}
	accounts := []struct{ login, role, region, city, branch string }{
		{"network-federal", "federal_manager", "", "", ""},
		{"network-regional", "regional_manager", "66", "", ""},
		{"network-city", "city_manager", "66", "66-ekb", ""},
		{"network-facility", "branch_manager", "66", "66-ekb", networkBranch},
		{"network-employee", "employee", "", "", networkBranch},
		{"network-operations", "operations", "66", "", ""},
	}
	for _, account := range accounts {
		rows, err := tx.Query(ctx, `SELECT coalesce(a.role,'') AS role, coalesce(a.region_id,'') AS region_id,
 coalesce(a.city_id,'') AS city_id, coalesce(a.branch_id,'') AS branch_id FROM public.users u
 LEFT JOIN actors a ON a.user_id=u.id WHERE u.username=$1`, account.login)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			if len(rows) != 1 || rows[0].GetString("role") != account.role || rows[0].GetString("region_id") != account.region ||
				rows[0].GetString("city_id") != account.city || rows[0].GetString("branch_id") != account.branch {
				return fmt.Errorf("demo login %s is already assigned to another account", account.login)
			}
			continue
		}
		user, err := db.Builder[*fs.User](tx).Create(ctx, fs.Map{
			"username": account.login, "email": account.login + "@postcode.example", "provider": "local",
			"provider_id": account.login, "active": true, "password": env("DEMO_PASSWORD", "PostCode-demo1!"),
		})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO actors(user_id,role,region_id,city_id,branch_id)
 VALUES($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''))`, user.ID.String(), account.role, account.region, account.city, account.branch); err != nil {
			return err
		}
	}
	return tx.Commit()
}
