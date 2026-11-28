# № 2 · Учёт показаний и тарифов

**Ветка:** `feat/02-metering` · **Пакеты и файлы:** `backend/internal/metering`, `frontend/src/features/metering`

> **Внимание:** в `postcode_energy_synthetic/README.md` внутри ZIP-архива учёт назван «№ 3 · Учёт коммуналки». Ваши файлы в архиве — `metering/*` и `demo/import_readings_*.csv`, а контрольная сверка — `analytics/monthly_consumption.csv`.

## Что уже готово в базисе
- Таблицы `meters`, `readings`, `tariffs` и реальный месячный расчёт `metering.Service.Calculation` с SHA-256 `calculation_id`, вкладом каждого прибора и `tariff_boundary` / `missing_reading` / `negative_delta` / `missing_tariff`.
- Фильтрация тарифов по `consumer_category` и `includes_vat` отделения, контроль одинаковых единиц измерения на ресурсе, дедупликация дублей в CSV-импорте и снятие UTF-8 BOM.
- Тесты границ тарифа, `go-sqlmock` и `TestTosnoReplay` (`OPS-47-005`, 1200 кВт·ч / 9600 ₽), выбор месяца и прибора в `Metering.vue`.

## Вход и передача соседям
- **Получаете от № 1:** `branch_id`, `region_id`, `consumer_category`, `includes_vat` и проверку прав `Record`/`Read`.
- **Передаёте № 3 и UI:** интерфейс `metering.Reader` (расчёт по любому ресурсу `water`, `EL`, `HEAT`, `GAS` и месяцу `YYYY-MM`).

## Задачи P0 (обязательно к 1 декабря)
1. **`[№ 2][P0]` Все 4 ресурса (`water`, `EL`, `HEAT`, `GAS`) на API и UI + сверка 34 месяцев архива**
   - Загрузить `metering/meters.csv`, `readings.csv`, `tariffs.csv` из `postcode_energy_synthetic.zip` в общую БД и сверить расчёты с `analytics/monthly_consumption.csv`.
   - Добавить перечень ресурсов отделения и переключатель ресурсов в [Metering.vue](../../frontend/src/features/metering/Metering.vue) (исключив зашитый `resource_id=water` в запросах).
2. **`[№ 2][P0]` Русский Excel CSV (`;`, запятая) и отчёт по спорным строкам**
   - Поддержать формат `data_replay/demo/import_readings_ru_excel.csv` (точка с запятой, запятая в числе, UTF-8/CP1251 при необходимости).
   - Для смешанных файлов (`import_readings_mixed.csv` / `import_readings_mixed_expected.json`) добавить подробный построчный отчёт с указанием принятых, совпавших и отклонённых строк с причинами.
3. **`[№ 2][P0]` Замена/сброс счётчика и сверка отрицательных дельт**
   - Реализовать сценарий замены или поверки прибора учёта (согласовав модель с № 3), чтобы корректно разделять реальную замену счётчика и ошибку ручного ввода.

## Задачи P1 (если останется время)
4. **`[№ 2][P1]` Экспорт расчётов и показаний в CSV/Excel**
   - Серверный эндпоинт выгрузки расчётов/показаний в пределах `Actor.BranchIDs` и кнопка экспорта в UI.
   - Сверка итоговых цифр и формул перед сдачей 1 декабря.

## Критерий готовности и проверки
- Все 4 ресурса отображаются по месяцам с детализацией приборов и тарифов; ручной ввод и CSV-импорт используют единую валидацию.
- `TestTosnoReplay`, `TestMeterBoundaries`, `TestRecordSQL` и эталонные расчёты `water-calculations.json` проходят без ошибок.
