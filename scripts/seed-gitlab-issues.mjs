#!/usr/bin/env node
import { execSync } from 'node:child_process'

const dryRun = process.argv.includes('--dry-run')
const updateExisting = process.argv.includes('--update')

function detectRemote() {
  const raw = execSync('git remote get-url origin', { encoding: 'utf8' }).trim()
  const httpsMatch = /^(https?:\/\/[^/]+)\/(.+?)(?:\.git)?$/.exec(raw)
  if (httpsMatch) {
    return { baseUrl: httpsMatch[1], projectPath: httpsMatch[2] }
  }
  const sshMatch = /^git@([^:]+):(.+?)(?:\.git)?$/.exec(raw)
  if (sshMatch) {
    return { baseUrl: `https://${sshMatch[1]}`, projectPath: sshMatch[2] }
  }
  throw new Error(`Unsupported git remote URL: ${raw}`)
}

const detected = detectRemote()
const gitlabUrl = (process.env.GITLAB_URL || detected.baseUrl).replace(/\/+$/, '')
const projectPath = process.env.GITLAB_PROJECT || detected.projectPath
const apiBase = `${gitlabUrl}/api/v4/projects/${encodeURIComponent(projectPath)}`
const token = process.env.GITLAB_TOKEN || ''

const milestones = [
  {
    title: '28-29 ноя · P0 MVP',
    due_date: '2026-11-29',
    description: 'Загрузка полного датасета 36 ОПС, 4 ресурса, живая БД-аналитика и LLM, жизненный цикл и календарь работ, заморозка OpenAPI.',
  },
  {
    title: '30 ноя · Репетиция и стенд',
    due_date: '2026-11-30',
    description: 'P1-улучшения при наличии времени, репетиция запуска с чистой БД на публичном стенде, запись скринкаста и сборка презентации.',
  },
  {
    title: '1 дек · Сдача проекта',
    due_date: '2026-12-01',
    description: 'Внутренний дедлайн загрузки итогового комплекта — 20:00 МСК (официальный — 23:59 МСК).',
  },
]

const labels = [
  { name: 'P0', color: '#d9534f', description: 'Обязательно для защиты MVP 1 декабря' },
  { name: 'P1', color: '#f0ad4e', description: 'Желательное расширение при наличии времени' },
  { name: 'critical', color: '#b60205', description: 'Критическая задача, влияющая на достоверность расчётов и моделей' },
  { name: 'deferred', color: '#7f8c8d', description: 'Осознанно отложено на пост-хакатонную итерацию' },
  { name: 'release', color: '#5cb85c', description: 'Сдача материалов, стенд, скринкаст, документация' },
  { name: 'integration', color: '#6f42c1', description: 'Общая стыковочная задача команды' },
  { name: 'module::01-registry', color: '#0b5394', description: '№ 1 · Реестр, доступ и инфраструктура' },
  { name: 'module::02-metering', color: '#134f5c', description: '№ 2 · Учёт показаний и тарифов' },
  { name: 'module::03-analytics', color: '#38761d', description: '№ 3 · Аналитика и LLM' },
  { name: 'module::04-operations', color: '#741b47', description: '№ 4 · Эксплуатация и сдача материалов' },
]

const issues = [
  {
    title: '[№ 1][P0] Загрузчик полного датасета 36 ОПС из postcode_energy_synthetic.zip',
    labels: ['P0', 'module::01-registry', 'integration'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/01-registry.md` и `docs/tasks/README.md`.',
      '',
      '### Что сделать',
      '- Расширить схему БД и реализовать идемпотентный сидер полного снимка `data/` из `postcode_energy_synthetic.zip` (36 ОПС, 3 региона).',
      '- Загрузить `registry/{branches,opening_hours,users,user_branch_access,equipment}.csv` и справочники `catalog/*`, связав пользователей с FastSchema.',
      '- Сохранить совместимость с демо `branch-a`/`branch-b` для `contracts/smoke.mjs --workflow`.',
    ].join('\n'),
  },
  {
    title: '[№ 1][P0] Расширенная карточка отделения и фильтры реестра',
    labels: ['P0', 'module::01-registry'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/01-registry.md`.',
      '',
      '### Что сделать',
      '- Добавить адрес, тип объекта, этажность, режим работы, ответственных, оборудование, `consumer_category` и `includes_vat` в API и `Registry.vue`.',
      '- Добавить фильтрацию списка отделений по региону и типу объекта.',
      '',
      '### Интеграция с #1',
      '- Карточки А/Б и фильтр по региону `77` работают при отсутствии архивных деталей и записи в `regions`. Для выборок карточек использовать `LEFT JOIN`.',
    ].join('\n'),
  },
  {
    title: '[№ 1][P0] Админ-формы управления доступом, справочниками и тарифами',
    labels: ['P0', 'module::01-registry'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/01-registry.md`.',
      '',
      '### Что сделать',
      '- Реализовать API и формы для роли `admin`: создание/редактирование карточки ОПС, назначение доступов пользователям, управление справочниками и тарифами.',
      '- Проверить, что не-админы получают `403` на административных маршрутах.',
      '',
      '### Интеграция с #1',
      '- Назначение прав поддерживает обычные и архивные учётные записи. Текущие явные привязки `actor_branch_access` ссылаются на `archive_users`. В приёмке проверить, что отозванный доступ остаётся отозванным после перезапуска.',
    ].join('\n'),
  },
  {
    title: '[№ 1][P1] Конструктор пользовательских полей 4 типов',
    labels: ['P1', 'module::01-registry'],
    milestone: '30 ноя · Репетиция и стенд',
    description: [
      'См. `docs/tasks/01-registry.md`.',
      '',
      '### Что сделать',
      '- Добавить создание через UI пользовательских полей типов «текст», `число`, `дата`, `да/нет` (`custom_field_definitions.csv`, `custom_field_values.csv`) и их отображение в карточке ОПС.',
    ].join('\n'),
  },
  {
    title: '[№ 1][Сдача] Публичный стенд (HTTPS) и итоговый комплект на Codenrock',
    labels: ['release', 'module::01-registry'],
    milestone: '1 дек · Сдача проекта',
    description: [
      'См. `docs/tasks/01-registry.md` и `PROJECT_CONTEXT.md`.',
      '',
      '### Что сделать',
      '- Развернуть публичный стенд MVP по HTTPS и проверить чистый запуск `docker compose up --build`.',
      '- Собрать и загрузить финальный комплект (репозиторий, публичная ссылка, презентация, скринкаст) до 20:00 МСК 1 декабря.',
    ].join('\n'),
  },
  {
    title: '[№ 2][P0] Все 4 ресурса (вода, электричество, тепло, газ) на API/UI и сверка 34 месяцев',
    labels: ['P0', 'module::02-metering'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/02-metering.md` (в архиве это `metering/*`, несмотря на опечатку нумерации в README архива).',
      '',
      '### Что сделать',
      '- Загрузить `metering/{meters,tariffs,readings}.csv` из `postcode_energy_synthetic.zip` и сверить суммы с `analytics/monthly_consumption.csv`.',
      '- Добавить список ресурсов отделения в API и переключатель ресурсов в `Metering.vue`.',
    ].join('\n'),
  },
  {
    title: '[№ 2][P0] Русский Excel CSV (разделитель ;) и отчёт по спорным строкам',
    labels: ['P0', 'module::02-metering'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/02-metering.md`.',
      '',
      '### Что сделать',
      '- Поддержать импорт русского Excel CSV (`data_replay/demo/import_readings_ru_excel.csv`: `;` и запятая в десятичных числах).',
      '- Для смешанных файлов (`import_readings_mixed.csv` / `import_readings_mixed_expected.json`) добавить подробный построчный отчёт по принятым/отклонённым строкам.',
    ].join('\n'),
  },
  {
    title: '[№ 2][P0] Обработка замены/сброса счётчика и сверка отрицательной дельты',
    labels: ['P0', 'module::02-metering'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/02-metering.md`.',
      '',
      '### Что сделать',
      '- Реализовать сценарий замены/поверки счётчика и согласовать статусы с № 3 так, чтобы случайный ввод ошибки оставался `negative_delta`, а подтверждённая замена корректно суммировала интервалы.',
    ].join('\n'),
  },
  {
    title: '[№ 2][P1] Серверный экспорт расчётов и показаний в CSV/Excel',
    labels: ['P1', 'module::02-metering'],
    milestone: '30 ноя · Репетиция и стенд',
    description: [
      'См. `docs/tasks/02-metering.md`.',
      '',
      '### Что сделать',
      '- Добавить экспорт расчётов и показаний с фильтрацией строго по `Actor.BranchIDs` и кнопку выгрузки в `Metering.vue`.',
    ].join('\n'),
  },
  {
    title: '[№ 3][P0] Живой расчёт истории и подбора похожих ОПС из БД',
    labels: ['P0', 'module::03-analytics'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/03-analytics.md` (в архиве это раздел `analytics/*`).',
      '',
      '### Что сделать',
      '- Заменить привязку к статическому `data/comparisons.json` на расчёт `own_history` и `similar_branches` по БД (регион, тип/площадь, проверка устойчивости превышения).',
      '- При нехватке аналогов явно пояснять ограничение; сохранить прохождение эталона `branch-b` для `smoke.mjs`.',
    ].join('\n'),
  },
  {
    title: '[№ 3][P0] Удельные показатели (на м² и посетителя), погода и рейтинг региона',
    labels: ['P0', 'module::03-analytics'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/03-analytics.md`.',
      '',
      '### Что сделать',
      '- Загрузить `analytics/monthly_attendance.csv` и `monthly_weather.csv`, добавить метрики на м² и посетителя (с безопасной обработкой 0/`null`).',
      '- Реализовать сводку региона с сортировкой по `priority_rub` в `Analytics.vue`.',
    ].join('\n'),
  },
  {
    title: '[№ 3][P0] Серверная интеграция разрешённой LLM и UI рекомендаций',
    labels: ['P0', 'module::03-analytics'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/03-analytics.md`.',
      '',
      '### Что сделать',
      '- Подключить серверный вызов разрешённой LLM (GigaChat / YandexGPT / Qwen / DeepSeek / локальная открытая модель; ключ только на сервере) с проверкой доступа к отделению.',
      '- Добавить в `Analytics.vue` кнопку «Получить рекомендацию» и вопрос; при недоступности LLM rule-based факты и запрос проверки должны работать без сбоев.',
    ].join('\n'),
  },
  {
    title: '[№ 3][P1] Проверка качества детектора на validation/anomaly_truth.csv',
    labels: ['P1', 'module::03-analytics'],
    milestone: '30 ноя · Репетиция и стенд',
    description: [
      'См. `docs/tasks/03-analytics.md`.',
      '',
      '### Что сделать',
      '- Проверить метрики обнаружения на `validation/anomaly_truth.csv` и зафиксировать пороги для техдокументации и презентации.',
    ].join('\n'),
  },
  {
    title: '[№ 4][P0] Полный жизненный цикл работ и создание плановых работ',
    labels: ['P0', 'module::04-operations'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/04-operations.md` (в архиве это `operations/*`).',
      '',
      '### Что сделать',
      '- Расширить статусы (`requested` -> `assigned` -> `in_progress` -> `completed` / `cancelled`), добавить результат выполнения и привязку подрядчика (`contractors.csv`).',
      '- Реализовать создание плановых работ (уборка, ТО, поверка, ремонт) без привязки к алерту.',
    ].join('\n'),
  },
  {
    title: '[№ 4][P0] Календарь работ, напоминания и журнал по доступным отделениям',
    labels: ['P0', 'module::04-operations'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/04-operations.md`.',
      '',
      '### Что сделать',
      '- Загрузить `operations/{work_orders,reminders}.csv` из архива.',
      '- Добавить календарь, просрочки/напоминания и общий журнал работ по всем доступным пользователю отделениям в `Operations.vue`.',
    ].join('\n'),
  },
  {
    title: '[№ 4][Сдача] Скринкаст, презентация (до 15 слайдов) и техдокументация',
    labels: ['release', 'module::04-operations'],
    milestone: '1 дек · Сдача проекта',
    description: [
      'См. `docs/tasks/04-operations.md` и `PROJECT_CONTEXT.md`.',
      '',
      '### Что сделать',
      '- Подготовить техдокументацию (роли, схема БД, данные, допущения).',
      '- Сделать презентацию PDF/PPTX (до 15 слайдов) и записать скринкаст с комментариями полного сценария.',
    ].join('\n'),
  },
  {
    title: '[Интеграция][P0] Стыковка БД на 36 ОПС, заморозка OpenAPI и локальная приёмка (29 ноя)',
    previousTitle: '[Интеграция][P0] Стыковка БД на 36 ОПС, заморозка OpenAPI и зелёный CI (29 ноя)',
    labels: ['P0', 'integration'],
    milestone: '28-29 ноя · P0 MVP',
    description: [
      'См. `docs/tasks/README.md`.',
      '',
      '### Что сделать',
      '- Из свежего клона командного GitLab поднять приложение по README, выполнить локально `check:contracts`, `test:api -- --workflow` и `metering-check`, записать SHA и результаты в MR. Зафиксировать `contracts/openapi.yaml`.',
    ].join('\n'),
  },
  {
    title: '[Интеграция][P0] Репетиция из чистой копии на стенде и проверка браузеров (30 ноя)',
    labels: ['P0', 'integration', 'release'],
    milestone: '30 ноя · Репетиция и стенд',
    description: [
      'См. `docs/tasks/README.md` и `PROJECT_CONTEXT.md` § 6.',
      '',
      '### Что сделать',
      '- Прогнать все сценарии приёмки из `PROJECT_CONTEXT.md` § 6 с чистого `docker compose up --build` в Chrome, Яндекс Браузере, Firefox и Edge.',
    ].join('\n'),
  },
  {
    title: '[Общая][CRITICAL][В работе] Пересмотреть расчёт рейтинга и индекса энергоэффективности (учёт электроотопления и сезонности)',
    previousTitle: '[Общая][CRITICAL][Отложено] Пересмотреть расчёт рейтинга и индекса энергоэффективности (учёт электроотопления и сезонности)',
    labels: ['critical', 'integration', 'module::03-analytics'],
    description: [
      '**Статус:** в работе с 1 декабря по новому поручению Дмитрия. Методика и ограничения прототипа: `docs/tasks/efficiency-index.md`. Изменение рабочего расчёта и общего API требует согласования владельца аналитики до слияния.',
      '',
      'См. `docs/tasks/README.md` и `docs/tasks/03-analytics.md`.',
      '',
      '### Суть проблемы',
      '- Текущий индекс энергоэффективности в `backend/internal/analytics/network.go` (`ElectricityProfile`) рассчитывается от базовой удельной нормы кВт·ч/м² по типу здания (`ops`, `office`, `warehouse`, `sorting_center`, `logistics_center`) с фиксированными коэффициентами зима (`1.15`) / лето (`1.08`).',
      '- **Не учитывается сезонность электричества на объектах с электроотоплением (`heating_type=electric`)**: зимой потребление электричества у таких ОПС закономерно кратно выше (см. ОПС Арейское · 12, Таскино · 11, Вындин Остров · 12 с индексом 500–766), что сейчас искажает рейтинг энергоэффективности и даёт ложные срабатывания.',
      '- Не учитываются климатическая зона и реальное отклонение температуры из `monthly_weather`, а также единая многоресурсная нормализация (`EL`, `HEAT`, `GAS`, `water`), режим работы и посещаемость.',
      '- При нулевом/неподтверждённом потреблении (например, `NET-16-KZN-OPS-02`, 0 кВт·ч из-за одинаковых показаний подряд) индекс сейчас падает до `0.00` и искажает среднее по сети/региону.',
      '',
      '### Что проработать',
      '1. Разделить профили и коэффициенты сезонности минимум по типу отопления (`heating_type = electric` vs центральное/газовое отопление) и по числу приборов тепла/ГВС.',
      '2. Ввести погодную нормализацию (градусо-сутки отопительного периода / `mean_temperature_c` и `normal_temperature_c`) для электричества при электроотоплении, тепла и газа.',
      '3. Определить формулу сводного рейтинга энергоэффективности по всем доступным ресурсам объекта с учётом графика работы и нормативов удельного расхода, откалибровав модель на `validation/anomaly_truth.csv`.',
      '4. Не допускать падения `efficiency_index` до `0.00` при неподтверждённых нулевых показаниях / `clarify_data` и пропусках (см. #32): возвращать `null` (исключая из среднего по региону/сети) с явной пометкой статуса сверки в UI, а для подтверждённого простоя ОПС — явно маркировать подтверждённый ноль.',
    ].join('\n'),
  },
  {
    title: '[Общая][Отложено] Детекция нулевых/отсутствующих показаний и маршрутизация задач (ОПС vs служба эксплуатации)',
    labels: ['deferred', 'integration', 'module::02-metering', 'module::03-analytics', 'module::04-operations'],
    description: [
      '**Статус:** пост-хакатонная доработка (по итогам разбора кейса «ОПС Казань · 02» за 2026-10).',
      '',
      'См. `docs/tasks/README.md`, `backend/internal/metering/calculation.go`, `backend/internal/analytics/analytics.go`, `backend/internal/operations/operations.go`, `backend/internal/operations/planning.go`.',
      '',
      '### Суть проблемы',
      '1. **Ложное «Полные данные» при нулевой дельте:** когда два подряд показания совпадают (как у `NET-16-KZN-OPS-02` в `2026-10`: расход `0 кВт·ч`, стоимость `0,00 ₽`), учёт выставляет `coverage = complete` («Полные данные»), а `analytics.Service.Alerts` проверяет только превышение (`actual > expected`). В итоге карточка пишет *«Запрос проверки по этому периоду не требуется»*, хотя расход упал с ~1 500 кВт·ч до нуля.',
      '2. **Избыточное участие службы эксплуатации (`operations`) в рутинной сверке и локальных задачах:** `POST /works` принимает только `check_consumption`, у роли `employee` нет доступа к разделу «Эксплуатация», а даже локальные работы ОПС (например, уборка, созданная `branch_manager`) зависают в `requested`, пока `operations` не назначит исполнителя.',
      '3. **Индекс ЭЭ при нуле:** сейчас падает в `0.00` — требование защиты от падения в `0` и маркировки статуса сверки добавлено в связанную задачу #30.',
      '',
      '### Что сделать',
      '#### 1. Детекция подозрительного нуля и отсутствия прироста (№ 2 и № 3)',
      '- В `analytics` (`Alerts` / расчёт статусов) выявлять резкое падение расхода до `0` при ненулевой истории/ожидаемом ориентире и направлять такой период в очередь **`clarify_data`** («Уточнить данные») с понятной причиной (например, *«Нулевой расход при ненулевой истории: проверьте показание или подтвердите простой ОПС»*).',
      '- Предусмотреть фиксацию результата сверки: если ноль **подтверждён** (например, объект не работал / закрыт), не считать период повторно аномалией и помечать как подтверждённый ноль; если найдена ошибка ввода/непереданное показание — обновлять замер.',
      '',
      '#### 2. Очередь «Уточнить данные» для ОПС без вызова группы эксплуатации (№ 2, № 3, № 4)',
      '- Сделать отдельный лёгкий поток/очередь задач **`clarify_data`** для ролей **`employee`** и **`branch_manager`** прямо в разделе «Учёт» / карточке ОПС, не отправляя такие запросы в диспетчеризацию `operations`.',
      '- В карточке задачи сверки дать работнику/руководителю ОПС действия: внести/скорректировать показание, подтвердить фактический нулевой расход (простой) с комментарием или нажать **«Передать в эксплуатацию»**, если обнаружена неисправность/зависание прибора учёта.',
      '',
      '#### 3. Разграничение ролей для остальных видов работ: когда нужна `operations`, а когда ОПС справляется само (№ 1 и № 4)',
      '- **Силами ОПС (`branch_manager` / `employee`, без ожидания диспетчеризации `operations`):**',
      '  - рутинная сверка показаний (`clarify_data`);',
      '  - уборка (`cleaning`);',
      '  - простые внутренние осмотры и локальные плановые задачи ОПС (дать `branch_manager` возможность назначать/начинать/закрывать собственные локальные работы без прохождения через `operations`).',
      '- **Через службу эксплуатации (`operations`):**',
      '  - техническое обслуживание (`maintenance`), поверка приборов (`verification`), ремонт (`repair`);',
      '  - работы по газу (`GAS`);',
      '  - подтверждённые сигналы перерасхода (`check_consumption`), требующие инженерного выезда или привлечения подрядчика.',
      '',
      '### Связанные задачи',
      '- #30 — защита `efficiency_index` от падения до `0.00` при неподтверждённых нулевых показаниях / `clarify_data` и учёт в пересмотре методики индекса ЭЭ.',
    ].join('\n'),
  },
]

if (dryRun) {
  console.log(JSON.stringify({ gitlabUrl, projectPath, milestonesCount: milestones.length, labelsCount: labels.length, issuesCount: issues.length, milestones, labels, issues: issues.map((i) => ({ title: i.title, milestone: i.milestone, labels: i.labels })) }, null, 2))
  process.exit(0)
}

if (!token) {
  console.error('Ошибка: задайте переменную окружения GITLAB_TOKEN (Personal Access Token с правом api).')
  console.error('Пример: GITLAB_TOKEN=<token> node scripts/seed-gitlab-issues.mjs')
  process.exit(1)
}

async function api(path, { method = 'GET', body } = {}) {
  const res = await fetch(`${apiBase}${path}`, {
    method,
    headers: {
      'PRIVATE-TOKEN': token,
      ...(body ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  const json = text ? JSON.parse(text) : null
  if (!res.ok) {
    throw new Error(`GitLab API ${method} ${path} -> ${res.status}: ${text}`)
  }
  return { json, headers: res.headers }
}

async function fetchAll(path) {
  const items = []
  let page = '1'
  while (page) {
    const sep = path.includes('?') ? '&' : '?'
    const { json, headers } = await api(`${path}${sep}per_page=100&page=${page}`)
    items.push(...json)
    page = headers.get('x-next-page') || ''
  }
  return items
}

const existingMilestones = await fetchAll('/milestones')
const milestoneByTitle = new Map(existingMilestones.map((m) => [m.title, m]))
for (const m of milestones) {
  if (!milestoneByTitle.has(m.title)) {
    const { json } = await api('/milestones', { method: 'POST', body: m })
    milestoneByTitle.set(json.title, json)
    console.log(`+ milestone: ${json.title}`)
  }
}

const existingLabels = await fetchAll('/labels')
const labelByName = new Map(existingLabels.map((l) => [l.name, l]))
for (const l of labels) {
  if (!labelByName.has(l.name)) {
    const { json } = await api('/labels', { method: 'POST', body: l })
    labelByName.set(json.name, json)
    console.log(`+ label: ${json.name}`)
  }
}

const existingIssues = await fetchAll('/issues?scope=all')
const issueByTitle = new Map(existingIssues.map((i) => [i.title, i]))
let created = 0
let updated = 0
let skipped = 0

for (const issue of issues) {
  const milestoneId = milestoneByTitle.get(issue.milestone)?.id
  const payload = {
    title: issue.title,
    description: issue.description,
    labels: issue.labels.join(','),
    ...(milestoneId ? { milestone_id: milestoneId } : {}),
  }
  const found = issueByTitle.get(issue.title) ?? issueByTitle.get(issue.previousTitle)
  if (!found) {
    const { json } = await api('/issues', { method: 'POST', body: payload })
    created++
    console.log(`+ issue #${json.iid}: ${json.title}`)
  } else if (updateExisting) {
    await api(`/issues/${found.iid}`, { method: 'PUT', body: payload })
    updated++
    console.log(`~ issue #${found.iid}: ${found.title}`)
  } else {
    skipped++
  }
}

console.log(`Готово: создано ${created}, обновлено ${updated}, уже существовало ${skipped}.`)
