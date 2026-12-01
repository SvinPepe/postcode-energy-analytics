<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Drawer from 'primevue/drawer'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import SelectButton from 'primevue/selectbutton'
import Tag from 'primevue/tag'
import { api, apiBlob, compareDecimal, money, number, resourceTitle, shiftPeriod, unitLabel } from '../../api'
import AppIcon from '../../components/AppIcon.vue'
import { ariaSortState, buildVisiblePages, nextSortState, sortGlyphFor } from '../../tableUtils'
import BranchAnalytics from './BranchAnalytics.vue'
import ResourceRatingDetails from './ResourceRatingDetails.vue'
import { electricityAlertIndex, electricityDeviationLabel, loadElectricityDeviations } from './electricityDeviations'

const props = defineProps(['branches', 'role', 'catalog', 'scopeId', 'initialContext'])
const emit = defineEmits(['open', 'works', 'context'])
const storageKey = `energy.analytics.${props.scopeId || props.role}`
let saved = {}
try {
  const parsed = JSON.parse(sessionStorage.getItem(storageKey) || '{}')
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) saved = parsed
} catch {
  /* Filters are optional. */
}

const catalogResources = props.catalog?.resources || []
const period = ref(props.initialContext?.period || saved.period || '2026-10')
const region = ref(props.initialContext?.branch_id ? props.branches.find(b => b.branch_id === props.initialContext.branch_id)?.region_id || '' : saved.region || '')
const mode = ref(
  ['quantity', 'per_m2', 'per_visitor'].includes(saved.mode) ? saved.mode : 'quantity',
)
const search = ref(saved.search || '')
const savedSort = ['name', 'overrun', 'deviation', ...catalogResources.map((item) => item.resource_id)].includes(saved.sortKey)
const sortKey = ref(savedSort ? saved.sortKey : 'overrun')
const sortDir = ref(savedSort && saved.sortDir === 'asc' ? 'asc' : 'desc')
const page = ref(1)
const pageSize = 10

const result = ref(null),
  loading = ref(false),
  error = ref(''),
  updated = ref('')
const deviations = ref({})
const resourceReport = ref(null)
const deviationError = ref(false)
const reportVariant = ref('xlsx_all'),
  reportDownloading = ref(false),
  reportError = ref('')
const reportOptions = [
  { id: 'xlsx_all', label: '261-ФЗ · XLSX (все листы)', format: 'xlsx', section: 'all' },
  { id: 'csv_consumption', label: '261-ФЗ · CSV (потребление)', format: 'csv', section: 'consumption' },
  { id: 'csv_works', label: '261-ФЗ · CSV (мероприятия)', format: 'csv', section: 'works' },
]
const detailBranch = ref(''),
  detailResource = ref('EL'),
  detailView = ref('consumption'),
  drawerOpen = ref(false)

let requestVersion = 0
watch(
  [drawerOpen, detailBranch, detailResource, period, region],
  () =>
    emit('context', {
      branch_id: drawerOpen.value ? detailBranch.value : '',
      resource_id: drawerOpen.value ? detailResource.value : '',
      period: period.value,
      region_id: region.value,
    }),
  { immediate: true },
)

const order = ['EL', 'water', 'HEAT', 'GAS']

const resources = computed(() =>
  [...(result.value?.resources || catalogResources)].sort((a, b) => {
    const left = order.indexOf(a.resource_id),
      right = order.indexOf(b.resource_id)
    return (
      (left < 0 ? 99 : left) - (right < 0 ? 99 : right) ||
      a.name.localeCompare(b.name, 'ru')
    )
  }),
)

const regionOptions = computed(
  () =>
    result.value?.regions || [
      ...new Map(
        (props.branches || []).map((b) => [
          b.region_id,
          { id: b.region_id, name: b.region_name || `Регион ${b.region_id}` },
        ]),
      ).values(),
    ],
)

const regionSelectOptions = computed(() => [
  { id: '__all__', name: 'Все доступные регионы' },
  ...regionOptions.value,
])
const regionSelect = computed({
  get: () => region.value || '__all__',
  set: (v) => { region.value = v === '__all__' ? '' : v },
})

const modes = [
  { id: 'quantity', title: 'Расход' },
  { id: 'per_m2', title: 'На м²' },
  { id: 'per_visitor', title: 'На посетителя' },
]

function metric(row, resource) {
  return row.metrics.find((item) => item.resource_id === resource.resource_id)
}

function metricById(row, resourceId) {
  return row.metrics.find((item) => item.resource_id === resourceId)
}

function value(item) {
  if (!item) return null
  return mode.value === 'per_m2'
    ? item.quantity_per_m2
    : mode.value === 'per_visitor'
      ? item.quantity_per_visitor
      : item.quantity
}

function overrunAssessment(row, electricity) {
  const entries = row.metrics.map((metric) => {
    // Both endpoints must describe the same measured volume and priced result.
    const modeled = metric.resource_id === 'EL' && metric.cost_status === 'complete' &&
      electricity?.excess_cost_rub != null &&
      electricity.actual_kwh != null && metric.quantity != null &&
      electricity.actual_cost_rub != null && metric.cost_rub != null &&
      compareDecimal(electricity.actual_kwh, metric.quantity) === 0 &&
      compareDecimal(electricity.actual_cost_rub, metric.cost_rub) === 0
    const amount = modeled ? electricity.excess_cost_rub : metric.priority_rub
    return { resourceId: metric.resource_id, amount, modeled }
  }).filter((entry) => entry.amount != null)
  const cents = entries.reduce((sum, entry) => sum + Math.round(Number(entry.amount) * 100), 0)
  return {
    entries,
    sum: entries.length ? cents / 100 : null,
    positive: entries.filter((entry) => Number(entry.amount) > 0)
      .sort((a, b) => Number(b.amount) - Number(a.amount)),
  }
}

function electricityIndex(row) {
  return deviations.value[row.branch_id]?.index ?? null
}

function resourceDeviationLabel(index) {
  return index == null ? 'Нет полной оценки' : electricityDeviationLabel(index)
}

const assessedRows = computed(() => (result.value?.rows || []).map((row) => ({
  ...row,
  overrun: overrunAssessment(row, deviations.value[row.branch_id]),
  rating: resourceReport.value?.objects[row.branch_id],
})))

const rows = computed(() => {
  const term = search.value.trim().toLocaleLowerCase('ru')
  return assessedRows.value.filter(
    (row) =>
      !term ||
      `${row.name} ${row.branch_id} ${row.address || ''} ${row.region_name || ''}`
        .toLocaleLowerCase('ru')
        .includes(term),
  )
})

function sortValue(row, key) {
  if (key === 'name') return row.name || ''
  if (key === 'overrun') return row.overrun.sum
  if (key === 'deviation') return row.rating?.index == null ? null : Number(row.rating.index)
  const m = metricById(row, key)
  const v = value(m)
  return v == null ? null : Number(v)
}

const sortedRows = computed(() => {
  const key = sortKey.value
  const dir = sortDir.value === 'asc' ? 1 : -1
  return [...rows.value].sort((a, b) => {
    const av = sortValue(a, key)
    const bv = sortValue(b, key)
    if (key === 'name') {
      return String(av).localeCompare(String(bv), 'ru') * dir || a.branch_id.localeCompare(b.branch_id)
    }
    if (av == null || bv == null) {
      return (av == null) - (bv == null) || a.name.localeCompare(b.name, 'ru')
    }
    if (av !== bv) return (av - bv) * dir
    return a.name.localeCompare(b.name, 'ru')
  })
})

const anomalies = computed(() =>
  rows.value.filter((row) => Number(electricityIndex(row)) > electricityAlertIndex),
)
const topProblems = computed(() =>
  [...anomalies.value].sort((a, b) =>
    Number(electricityIndex(b)) - Number(electricityIndex(a)) || a.name.localeCompare(b.name, 'ru'),
  ).slice(0, 5),
)
const assessedCount = computed(() => rows.value.filter((row) => electricityIndex(row) != null).length)
const totalOverrun = computed(() => {
  let cents = 0
  let count = 0
  for (const row of rows.value) {
    const v = row.overrun.sum
    if (v != null) {
      cents += Math.round(v * 100)
      count += 1
    }
  }
  return { sum: count ? cents / 100 : null, count }
})

const pageCount = computed(() => Math.max(1, Math.ceil(sortedRows.value.length / pageSize)))
const pagedRows = computed(() =>
  sortedRows.value.slice((page.value - 1) * pageSize, page.value * pageSize),
)
const pageRangeText = computed(() => {
  if (!sortedRows.value.length) return '0 из 0'
  const start = (page.value - 1) * pageSize + 1
  const end = Math.min(page.value * pageSize, sortedRows.value.length)
  return `${start}–${end} из ${sortedRows.value.length}`
})
const visiblePages = computed(() => buildVisiblePages(page.value, pageCount.value))

const detailRow = computed(() => assessedRows.value.find((row) => row.branch_id === detailBranch.value))
const detailOverrunBasis = computed(() =>
  detailRow.value?.overrun.entries.find((entry) => entry.resourceId === detailResource.value)?.modeled
    ? 'modeled' : 'comparison',
)

const visitorPlural = new Intl.PluralRules('ru')
function attendanceTitle(attendance) {
  if (!attendance || attendance.visitors === null) return 'Нет посещаемости'
  const word = {
    one: 'посетитель',
    few: 'посетителя',
    many: 'посетителей',
    other: 'посетителя',
  }[visitorPlural.select(attendance.visitors)]
  return `${number(attendance.visitors)} ${word}`
}

function persist() {
  try {
    sessionStorage.setItem(
      storageKey,
      JSON.stringify({
        period: period.value,
        region: region.value,
        mode: mode.value,
        search: search.value,
        sortKey: sortKey.value,
        sortDir: sortDir.value,
      }),
    )
  } catch {
    /* Unavailable storage does not prevent comparison. */
  }
}

async function load() {
  const version = ++requestVersion
  if (!/^[0-9]{4}-(0[1-9]|1[0-2])$/.test(period.value)) {
    error.value = 'Выбери месяц для сравнения.'
    result.value = null
    loading.value = false
    return
  }
  loading.value = true
  error.value = ''
  const query = new URLSearchParams({ period: period.value })
  if (region.value) query.set('region_id', region.value)
  try {
    const [data, estimates, rating] = await Promise.all([
      api('/analytics/overview?' + query),
      loadElectricityDeviations(period.value).catch(() => null),
      api('/analytics/resource-rating?' + new URLSearchParams({ period: period.value })).catch(() => null),
    ])
    if (version !== requestVersion) return
    if (region.value && !data.regions.some((r) => r.id === region.value)) {
      region.value = ''
      return
    }
    result.value = data
    deviations.value = estimates || {}
    deviationError.value = estimates === null
    resourceReport.value = rating
    updated.value = new Intl.DateTimeFormat('ru-RU', {
      hour: '2-digit',
      minute: '2-digit',
    }).format(new Date())
  } catch (e) {
    if (version === requestVersion) {
      error.value = e.message
      result.value = null
    }
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

watch([period, region], () => {
  page.value = 1
  persist()
  drawerOpen.value = false
  load()
})
watch([mode, search, sortKey, sortDir], () => {
  page.value = 1
  persist()
})
watch(pageCount, (next) => {
  if (page.value > next) page.value = next
})
onMounted(async () => {
  await load()
  const target=props.initialContext
  if(target?.branch_id && props.branches.some(b=>b.branch_id===target.branch_id)) {
    openDetail(target.branch_id,target.resource_id)
  }
})

function stepMonth(delta) {
  const next = shiftPeriod(period.value, delta)
  if (next) period.value = next
}

function toggleSort(key) {
  const next = nextSortState(sortKey.value, sortDir.value, key, ['name'])
  sortKey.value = next.key
  sortDir.value = next.dir
  page.value = 1
}

const ariaSortFor = (key) => ariaSortState(sortKey.value, sortDir.value, key)
const sortGlyph = (key) => sortGlyphFor(sortKey.value, sortDir.value, key)

function missing(item) {
  if (!item) return 'Нет данных'
  if (item.assessment_status === 'no_meter') return 'Нет прибора'
  if (item.quantity === null) return 'Неполные замеры'
  if (mode.value === 'per_visitor')
    return item.per_visitor_status === 'zero_visitors'
      ? '0 посетителей'
      : 'Нет посещаемости'
  if (mode.value === 'per_m2') return 'Нет площади'
  return 'Нет данных'
}
function unit(resource) {
  return `${unitLabel(resource.unit_label || resource.unit, resource.resource_id)}${mode.value === 'per_m2' ? '/м²' : mode.value === 'per_visitor' ? '/пос.' : ''}`
}

function formatMetric(item) {
  const raw = value(item)
  if (raw === null || raw === undefined) return ''
  return number(raw)
}

function openDetail(branchId, resourceId) {
  detailView.value = 'consumption'
  detailBranch.value = branchId
  detailResource.value = resourceId || resources.value[0]?.resource_id || 'EL'
  drawerOpen.value = true
}

function openResourceRating(branchId) {
  detailView.value = 'rating'
  detailBranch.value = branchId
  detailResource.value = ''
  drawerOpen.value = true
}

function openOverrun(row) {
  openDetail(row.branch_id, row.overrun.positive[0]?.resourceId || 'EL')
}

function openBranchMetering(branchId) {
  drawerOpen.value = false
  emit('open', branchId)
}

function handleWorksRedirect(branchId) {
  drawerOpen.value = false
  emit('works', branchId)
}

function signed(val) {
  return val === null
    ? 'Нет данных'
    : `${Number(val) > 0 ? '+' : ''}${number(val)}`
}

async function downloadReport261() {
  if (!/^[0-9]{4}-(0[1-9]|1[0-2])$/.test(period.value)) {
    reportError.value = 'Выберите корректный месяц для отчёта.'
    return
  }
  const opt = reportOptions.find((item) => item.id === reportVariant.value) || reportOptions[0]
  reportDownloading.value = true
  reportError.value = ''
  try {
    const query = new URLSearchParams({
      period: period.value,
      format: opt.format,
      section: opt.section,
    })
    if (region.value) query.set('region_id', region.value)
    const blob = await apiBlob('/analytics/report-261fz?' + query)
    const objectURL = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = objectURL
    const suffix = opt.format === 'csv' && opt.section === 'works' ? '-works' : ''
    link.download = `report-261fz-${period.value}${suffix}.${opt.format}`
    link.click()
    setTimeout(() => URL.revokeObjectURL(objectURL), 0)
  } catch (e) {
    reportError.value = e.message || 'Не удалось выгрузить отчёт 261-ФЗ.'
  } finally {
    reportDownloading.value = false
  }
}
</script>

<template>
  <section class="panel overview-controls" aria-label="Настройки аналитики">
    <div class="toolbar">
      <div>
        <h2>Рейтинг и аналитика объектов</h2>
        <p class="muted">Сортируйте таблицу по заголовку нужного столбца и нажимайте на показатель или «Разбор» для детального анализа.</p>
      </div>
      <div class="toolbar-actions">
        <Select
          v-model="reportVariant"
          :options="reportOptions"
          optionLabel="label"
          optionValue="id"
          class="report-select"
          aria-label="Формат отчёта 261-ФЗ"
        />
        <Button
          type="button"
          :label="reportDownloading ? 'Формирую…' : 'Отчёт 261-ФЗ'"
          severity="secondary"
          outlined
          size="small"
          :disabled="loading || reportDownloading || !result"
          @click="downloadReport261"
        />
        <Button
          type="button"
          :label="loading ? 'Обновляю…' : 'Обновить'"
          severity="secondary"
          outlined
          size="small"
          :disabled="loading"
          @click="load"
        />
      </div>
    </div>
    <p v-if="reportError" class="notice notice-error" role="alert">{{ reportError }}</p>

    <div class="overview-filters">
      <label class="filter-field">
        Месяц
        <div class="month-stepper">
          <Button type="button" severity="secondary" outlined aria-label="Предыдущий месяц" @click="stepMonth(-1)">
            <AppIcon name="arrowLeft" :size="15" />
          </Button>
          <input type="month" v-model="period" aria-label="Месяц аналитики" />
          <Button type="button" severity="secondary" outlined aria-label="Следующий месяц" @click="stepMonth(1)">
            <AppIcon name="arrowRight" :size="15" />
          </Button>
        </div>
      </label>
      <div class="filter-field">
        <span class="filter-label">Регион</span>
        <Select
          v-model="regionSelect"
          :options="regionSelectOptions"
          optionLabel="name"
          optionValue="id"
          filter
          filterPlaceholder="Поиск региона"
          emptyFilterMessage="Регионы не найдены"
          aria-label="Регион аналитики"
        />
      </div>
      <label class="branch-search filter-field">
        Найти объект
        <InputText
          type="search"
          v-model="search"
          placeholder="Название, адрес, код или регион"
          aria-label="Найти объект"
        />
      </label>
    </div>

    <div class="mode-line">
      <SelectButton
        v-model="mode"
        :options="modes"
        optionLabel="title"
        optionValue="id"
        :allowEmpty="false"
        aria-label="Показатель расхода"
      />
      <span class="muted" role="status" aria-live="polite">
        {{
          loading
            ? 'Загружаю показатели…'
            : updated
              ? `Обновлено в ${updated}`
              : ''
        }}
      </span>
    </div>
  </section>

  <div v-if="error" class="panel" role="alert">
    <p class="notice notice-error">{{ error }}</p>
    <Button type="button" label="Повторить загрузку" severity="secondary" @click="load" />
  </div>

  <template v-if="result">
    <div class="kpi-grid" :aria-busy="loading">
      <div class="kpi-card">
        <small>Объектов в выборке</small>
        <strong>{{ rows.length }} <span v-if="rows.length !== result.rows.length" class="kpi-sub">из {{ result.rows.length }}</span></strong>
      </div>
      <div class="kpi-card" :class="{ 'kpi-danger': anomalies.length > 0 }">
        <small>Расход электричества выше ожидаемого более чем на 20%</small>
        <strong>{{ assessedCount ? anomalies.length : '—' }} <span v-if="assessedCount" class="kpi-sub">из {{ assessedCount }} оценённых</span></strong>
        <small v-if="assessedCount < rows.length">Оценены {{ assessedCount }} из {{ rows.length }} объектов</small>
      </div>
      <div class="kpi-card" :class="{ 'kpi-warning': totalOverrun.sum && totalOverrun.sum > 0 }">
        <small>Оценка перерасхода по ресурсам · {{ result.period }}</small>
        <strong>{{
          totalOverrun.sum === null
            ? 'Нет полной оценки'
            : money(totalOverrun.sum)
        }}</strong>
        <small v-if="totalOverrun.count">Сумма доступных оценок по {{ totalOverrun.count }} из {{ rows.length }} объектов</small>
      </div>
    </div>

    <section v-if="rows.length" class="panel top5-panel" aria-label="Отклонения от ожидаемого расхода">

      <div class="top5-head">
        <div>
          <h3>Отклонения от ожидаемого расхода</h3>
          <p class="muted">До пяти объектов, где расход электричества выше ожидаемого более чем на 20%. Ориентир учитывает историю объекта, отопление, погоду и режим работы.</p>
        </div>
      </div>
      <p v-if="deviationError" class="muted">Не удалось загрузить отклонения. Нажмите «Обновить», чтобы повторить.</p>
      <p v-else-if="!assessedCount" class="muted">Недостаточно данных для оценки объектов в выборке.</p>
      <p v-else-if="!topProblems.length" class="muted">Среди оценённых объектов нет превышений более чем на 20%.</p>
      <div v-else class="top5-grid">
        <button
          v-for="(item, idx) in topProblems"
          :key="item.branch_id"
          type="button"
          class="top5-card"
          @click="openDetail(item.branch_id, 'EL')"
        >
          <div class="top5-card-top">
            <span class="top5-rank">#{{ idx + 1 }}</span>
            <Tag
              :value="electricityDeviationLabel(electricityIndex(item))"
              severity="danger"
            />
          </div>
          <strong class="top5-name">{{ item.name }}</strong>
          <small class="top5-meta">{{ item.address || item.region_name || item.branch_id }}</small>
          <div class="top5-foot">
            <span class="top5-cta">Разобрать расход →</span>
          </div>
        </button>
      </div>
    </section>

    <section class="panel ranking-panel" :aria-busy="loading">
      <div class="ranking-intro">
        <div>
          <p><b>Рейтинг объектов</b></p>
          <small id="ranking-comparison">
            Процент сравнивает общий расход объекта с ожидаемым. Сумма показывает оценку перерасхода в рублях.
            Нажмите на процент или сумму, чтобы увидеть расчёт.

          </small>
        </div>
        <p v-if="!resourceReport" class="muted" role="status">Не удалось загрузить отклонения по всем ресурсам. Нажмите «Обновить», чтобы повторить.</p>
      </div>

      <div class="table-wrap">
        <table class="resource-table" aria-label="Рейтинг объектов" aria-describedby="ranking-comparison">

          <thead>
            <tr>
              <th scope="col" class="rank-col">#</th>
              <th scope="col" class="branch-column" :aria-sort="ariaSortFor('name')">
                <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'name' }" @click="toggleSort('name')">
                  <span>Объект</span>
                  <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('name') }}</span>
                </button>
              </th>
              <th
                v-for="resource in resources"
                :key="resource.resource_id"
                scope="col"
                :aria-sort="ariaSortFor(resource.resource_id)"
              >
                <button
                  type="button"
                  class="th-sort-btn"
                  :class="{ active: sortKey === resource.resource_id }"
                  @click="toggleSort(resource.resource_id)"
                >
                  <span>{{ resource.name }} <small>{{ mode === 'quantity' ? `Факт, ${unit(resource)}` : unit(resource) }}</small></span>
                  <span class="sort-glyph" aria-hidden="true">{{ sortGlyph(resource.resource_id) }}</span>
                </button>
              </th>
              <th scope="col" class="deviation-column" :aria-sort="ariaSortFor('deviation')">
                <button
                  type="button"
                  class="th-sort-btn"
                  :class="{ active: sortKey === 'deviation' }"
                  @click="toggleSort('deviation')"
                >
                  <span>К ожидаемому расходу <small>По всем ресурсам, %</small></span>
                  <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('deviation') }}</span>
                </button>
              </th>
              <th scope="col" class="priority-column" :aria-sort="ariaSortFor('overrun')">
                <button
                  type="button"
                  class="th-sort-btn"
                  :class="{ active: sortKey === 'overrun' }"
                  @click="toggleSort('overrun')"
                >
                  <span>Оценка перерасхода, ₽ <small>За выбранный месяц</small></span>
                  <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('overrun') }}</span>
                </button>
              </th>
              <th scope="col" class="action-col">Разбор</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(row, idx) in pagedRows"
              :key="row.branch_id"
              :class="{
                'row-expanded': drawerOpen && detailBranch === row.branch_id,
              }"
            >
              <td class="rank-col">
                <span class="rank-number" :class="{ 'first-rank': (page - 1) * pageSize + idx === 0 }">
                  {{ (page - 1) * pageSize + idx + 1 }}
                </span>
              </td>
              <td class="branch-column">
                <button
                  type="button"
                  class="branch-name branch-link"
                  @click="openDetail(row.branch_id, 'EL')"
                >
                  {{ row.name }}
                </button>
                <small v-if="row.address" class="branch-address">{{ row.address }}</small>
                <small class="branch-meta">
                  {{ row.branch_id }} · {{ row.region_name || `Регион ${row.region_id}` }} · {{ number(row.area_m2) }} м²
                </small>
                <small class="attendance-context">
                  {{ attendanceTitle(row.attendance) }}<template v-if="row.attendance?.context"> · {{ row.attendance.context }}</template>
                </small>
              </td>
              <td
                v-for="resource in resources"
                :key="resource.resource_id"
                :class="{ 'col-sorted': sortKey === resource.resource_id }"
              >
                <button
                  v-if="value(metric(row, resource)) !== null"
                  type="button"
                  class="quantity-button"
                  :disabled="loading"
                  :title="metric(row, resource)?.assessment_status === 'clarify_data' ? 'Требуется сверка показаний на объекте' : undefined"
                  :aria-label="`${row.name}: открыть расчёт — ${resource.name}`"
                  @click="openDetail(row.branch_id, resource.resource_id)"
                >
                  {{ formatMetric(metric(row, resource)) }}
                </button>
                <span v-else class="missing-value">{{ missing(metric(row, resource)) }}</span>
                <small v-if="value(metric(row, resource)) !== null">{{ unit(resource) }}</small>
                <small
                  v-if="metric(row, resource)?.assessment_status === 'clarify_data' && value(metric(row, resource)) !== null"
                  class="clarify-hint"
                >
                  сверка
                </small>
              </td>
              <td class="deviation-column" :class="{ 'col-sorted': sortKey === 'deviation' }">
                <button
                  v-if="row.rating?.resources.length"
                  type="button"
                  class="quantity-button"
                  :aria-label="`${row.name} · ${resourceDeviationLabel(row.rating.index)} · разбор по ресурсам`"
                  @click="openResourceRating(row.branch_id)"
                >
                  {{ resourceDeviationLabel(row.rating.index) }}
                </button>
                <span v-else class="missing-value">—</span>
                <small v-if="Number(row.rating?.index) >= 200">×{{ number(Number(row.rating.index) / 100) }}</small>
              </td>
              <td class="priority-column" :class="{ 'col-sorted': sortKey === 'overrun' }">
                <button
                  v-if="row.overrun.sum > 0"
                  type="button"
                  class="priority-money is-excess quantity-button overrun-link"
                  :aria-label="`${row.name}: разобрать оценку ${money(row.overrun.sum)}`"
                  @click="openOverrun(row)"
                >
                  {{ row.overrun.positive.length === 1 ? `${resourceTitle(row.overrun.positive[0].resourceId)} · ` : '' }}{{ money(row.overrun.sum) }}
                </button>
                <strong v-else-if="row.overrun.sum !== null" class="priority-money">{{ money(row.overrun.sum) }}</strong>
                <span v-else class="missing-value">Нет оценки</span>
                <small v-if="row.overrun.positive.length === 1">
                  {{ row.overrun.positive[0].modeled ? 'С учётом погоды и режима' : 'По истории или аналогам' }}
                </small>
                <small v-for="item in row.overrun.positive.length > 1 ? row.overrun.positive : []" :key="item.resourceId">
                  {{ resourceTitle(item.resourceId) }} · {{ money(item.amount) }}<template v-if="item.modeled"> · с учётом условий</template>
                </small>
              </td>
              <td class="action-col">
                <button
                  type="button"
                  class="quiet-button"
                  @click="openDetail(row.branch_id, resources[0]?.resource_id || 'EL')"
                >
                  Разбор
                  <AppIcon name="arrowRight" :size="14" />
                </button>
              </td>
            </tr>
            <tr v-if="!pagedRows.length">
              <td :colspan="resources.length + 5" class="empty-state">
                <b>{{ search ? 'Объекты не найдены' : 'Нет доступных объектов' }}</b>
                <p>
                  {{
                    search
                      ? 'Попробуйте другое название, адрес или код объекта.'
                      : 'Выберите другой регион или проверьте права доступа.'
                  }}
                </p>
                <Button v-if="search" type="button" label="Очистить поиск" severity="secondary" @click="search = ''" />
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="table-pagination">
        <small class="muted">
          Показано {{ pageRangeText }}<template v-if="rows.length !== result.rows.length"> (отфильтровано из {{ result.rows.length }})</template>.
        </small>
        <div v-if="pageCount > 1" class="pagination-controls" role="navigation" aria-label="Страницы таблицы">
          <Button
            type="button"
            label="Назад"
            size="small"
            severity="secondary"
            outlined
            :disabled="page <= 1"
            @click="page = Math.max(1, page - 1)"
          />
          <template v-for="(item, idx) in visiblePages" :key="`${item}:${idx}`">
            <span v-if="item === '...'" class="page-ellipsis" aria-hidden="true">…</span>
            <button
              v-else
              type="button"
              class="page-num-btn"
              :class="{ active: item === page }"
              :aria-current="item === page ? 'page' : undefined"
              @click="page = item"
            >
              {{ item }}
            </button>
          </template>
          <Button
            type="button"
            label="Вперёд"
            size="small"
            severity="secondary"
            outlined
            :disabled="page >= pageCount"
            @click="page = Math.min(pageCount, page + 1)"
          />
        </div>
      </div>
    </section>

    <section class="weather-section" aria-label="Погодный контекст">
      <div class="weather-title">
        <h2>Погодный контекст · {{ result.period }}</h2>
        <small>Погода учитывается в прогнозе расхода электричества для объектов с достаточной историей.</small>
      </div>
      <div v-if="result.weather.length" class="weather-grid">
        <article v-for="weather in result.weather" :key="weather.region_id" class="panel weather-card">
          <small>
            {{
              result.regions.find((r) => r.id === weather.region_id)?.name ||
              `Регион ${weather.region_id}`
            }}
          </small>
          <div class="weather-main">
            <strong>
              {{
                weather.mean_temperature_c === null
                  ? 'Нет данных'
                  : `${number(weather.mean_temperature_c)} °C`
              }}
            </strong>
            <span>средняя за месяц</span>
          </div>
          <p>
            Норма:
            {{
              weather.normal_temperature_c === null
                ? 'нет данных'
                : `${number(weather.normal_temperature_c)} °C`
            }}
            · отклонение
            {{
              weather.temperature_delta_c === null
                ? 'нет данных'
                : `${signed(weather.temperature_delta_c)} °C`
            }}
          </p>
          <small>{{ weather.station_proxy }}</small>
          <Tag
            v-if="weather.source.startsWith('synthetic')"
            value="Синтетические данные"
            severity="info"
            class="synthetic-tag"
          />
        </article>
      </div>
      <div v-else class="panel muted">
        За этот месяц погодных данных для выбранных регионов нет.
      </div>
    </section>

    <Drawer
      v-model:visible="drawerOpen"
      position="right"
      class="app-drawer"
      :header="detailRow ? `${detailRow.name}` : 'Разбор объекта'"
    >
      <div v-if="detailBranch" class="drawer-body">
        <template v-if="detailView === 'rating'">
          <ResourceRatingDetails
            v-if="detailRow?.rating && resourceReport"
            :rating="detailRow.rating"
            :baseline-year="resourceReport.baseline_year"
            :reference-prices="resourceReport.reference_prices"
          />
          <p v-else class="muted">Нет данных для разбора по ресурсам.</p>
        </template>
        <template v-else>
          <div class="drawer-subbar">
            <div class="drawer-resource-pills" role="group" aria-label="Ресурс разбора">
              <button
                v-for="r in resources"
                :key="r.resource_id"
                type="button"
                class="resource-chip compact"
                :aria-pressed="detailResource === r.resource_id"
                @click="detailResource = r.resource_id"
              >
                {{ r.name }}
              </button>
            </div>
            <Button
              type="button"
              label="Открыть учёт"
              severity="secondary"
              size="small"
              @click="openBranchMetering(detailBranch)"
            />
          </div>
          <section v-if="detailRow?.overrun.sum > 0" class="drawer-overrun" aria-label="Оценка перерасхода по объекту">
            <p>Оценка перерасхода по ресурсам <strong>{{ money(detailRow.overrun.sum) }}</strong></p>
            <ul>
              <li v-for="item in detailRow.overrun.positive" :key="item.resourceId">
                <button type="button" class="resource-chip compact" :aria-pressed="detailResource === item.resourceId" @click="detailResource = item.resourceId">
                  {{ resourceTitle(item.resourceId) }} · {{ money(item.amount) }}
                </button>
              </li>
            </ul>
          </section>
          <BranchAnalytics
            :key="`${detailBranch}:${detailResource}:${result.period}`"
            :branch="detailBranch"
            :role="role"
            :initial-period="result.period"
            :resource-id="detailResource"
            :overrun-basis="detailOverrunBasis"
            @works="handleWorksRedirect"
          />
        </template>
      </div>
    </Drawer>
  </template>
  <div v-else-if="loading" class="panel" role="status">
    Загружаю сводку объектов…
  </div>
</template>

<style scoped src="./analytics.css"></style>
