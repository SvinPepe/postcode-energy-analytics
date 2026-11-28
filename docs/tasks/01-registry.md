# № 1 · Реестр, доступ и инфраструктура

**Ветка:** `feat/01-registry` · **Пакеты и файлы:** `backend/internal/registry`, `backend/internal/api`, `backend/cmd/server`, `frontend/src/features/registry`, `frontend/src/App.vue`, `compose.yaml`

## Что уже готово в базисе
- Вход через FastSchema JWT для 5 ролей (`employee`, `head`, `manager`, `operations`, `admin`), проверка доступа к отделению и действию на каждом запросе.
- Список отделений в одном SQL-запросе (`Branches`), колонки `consumer_category` и `includes_vat` в `branches`.
- Загрузка, просмотр (через Bearer JWT) и удаление фотографий отделений в томе `photos` (`/branches/{branch}/photos`).
- Интерфейсы модулей в `api.Server`, graceful shutdown в `main.go`, `go-sqlmock` и `httptest` тесты.

## Вход и передача соседям
- **Передаёте № 2–4:** стабильные `branch_id`, `region_id`, `area_m2`, `consumer_category`, `includes_vat`, контекст `Actor` и единый механизм `protect`/`Allows` для любых новых эндпоинтов (включая экспорт и LLM).
- **Данные из архива:** `registry/{branches,opening_hours,users,user_branch_access,equipment}.csv`, `catalog/*`, `assets/*`.

## Задачи P0 (обязательно к 1 декабря)
1. **`[№ 1][P0]` Загрузчик полного датасета 36 ОПС из `postcode_energy_synthetic.zip`**
   - Расширить схему `registry`/`metering`/`analytics`/`operations` и реализовать идемпотентный сидер полного снимка `data/` (36 отделений, 3 региона).
   - Согласовать с № 2–4 режим запуска (например, загрузка полного набора плюс сохранение демо `branch-a`/`branch-b` или отдельный профиль), чтобы `contracts/smoke.mjs --workflow` продолжал проходить.
2. **`[№ 1][P0]` Расширенная карточка отделения и фильтры реестра**
   - Добавить поля отделения (адрес, тип, этажность, режим работы, ответственные, оборудование, категория потребителя и признак НДС) в API и UI (`Registry.vue`).
   - Реализовать фильтрацию отделений по региону и типу объекта.
3. **`[№ 1][P0]` Админ-формы управления доступом, справочниками и тарифами**
   - Формы и API для роли `admin`: создание/редактирование карточки отделения, привязка прав доступа пользователей, редактирование справочников (`branch_types`, `equipment_types`, `resources`, `work_types`) и тарифов.
4. **`[№ 1][Сдача]` Публичный стенд и итоговый комплект сдачи (до 20:00 МСК 1 дек)**
   - Поднять публичный MVP по HTTPS, прогнать чистый `docker compose up --build` и собрать финальный комплект на Codenrock.

## Задачи P1 (если останется время)
5. **`[№ 1][P1]` Конструктор пользовательских полей 4 типов**
   - Добавить через интерфейс создание кастомных параметров типа `text`, `number`, `date`, `boolean` (`custom_field_definitions.csv`, `custom_field_values.csv`) и их редактирование на карточке ОПС.

## Критерий готовности и проверки
- `employee` и `head` видят и редактируют только свои объекты, `403` на чужие отделения работает на всех новых маршрутах (включая фото, экспорт и LLM).
- После `docker compose restart` сохраняются отделения, права, справочники и загруженные фотографии.
- Проходят `go test -v ./internal/registry ./internal/api` и `npm run test:api -- --workflow`.
