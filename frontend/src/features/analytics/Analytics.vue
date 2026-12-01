<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Drawer from 'primevue/drawer'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import SelectButton from 'primevue/selectbutton'
import Tag from 'primevue/tag'
import { api, money, number, shiftPeriod, unitLabel } from '../../api'
import AppIcon from '../../components/AppIcon.vue'
import { ariaSortState, buildVisiblePages, nextSortState, sortGlyphFor } from '../../tableUtils'
import { indexSeverity } from '../network/networkMetrics'
import BranchAnalytics from './BranchAnalytics.vue'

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
const sortKey = ref(typeof saved.sortKey === 'string' && saved.sortKey ? saved.sortKey : 'efficiency_index')
const sortDir = ref(saved.sortDir === 'asc' ? 'asc' : 'desc')
const page = ref(1)
const pageSize = 10

const result = ref(null),
  loading = ref(false),
  error = ref(''),
  updated = ref('')
const detailBranch = ref(''),
  detailResource = ref('EL'),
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

function rowOverrunRub(row) {
  if (row.priority_rub != null) return Number(row.priority_rub)
  const vals = (row.metrics || [])
    .filter((m) => m.priority_rub != null)
    .map((m) => Number(m.priority_rub))
  if (!vals.length) return null
  return vals.reduce((sum, v) => sum + v, 0)
}

const rows = computed(() => {
  const term = search.value.trim().toLocaleLowerCase('ru')
  return (result.value?.rows || []).filter(
    (row) =>
      !term ||
      `${row.name} ${row.branch_id} ${row.address || ''} ${row.region_name || ''}`
        .toLocaleLowerCase('ru')
        .includes(term),
  )
})

function sortValue(row, key) {
  if (key === 'name') return row.name || ''
  if (key === 'efficiency_index') return row.efficiency_index == null ? null : Number(row.efficiency_index)
  if (key === 'overrun') return rowOverrunRub(row)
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

const topProblems = computed(() =>
  [...rows.value]
    .filter((row) => (row.efficiency_index != null && Number(row.efficiency_index) > 100) || (rowOverrunRub(row) || 0) > 0)
    .sort((a, b) => {
      const ae = a.efficiency_index == null ? -1 : Number(a.efficiency_index)
      const be = b.efficiency_index == null ? -1 : Number(b.efficiency_index)
      if (ae !== be) return be - ae
      return (rowOverrunRub(b) || 0) - (rowOverrunRub(a) || 0) || a.name.localeCompare(b.name, 'ru')
    })
    .slice(0, 5),
)

const assessedCount = computed(() => rows.value.filter((r) => r.efficiency_index != null).length)
const anomalyCount = computed(
  () => rows.value.filter((r) => r.efficiency_index != null && Number(r.efficiency_index) > 120).length,
)
const totalOverrun = computed(() => {
  let sum = 0
  let count = 0
  for (const row of rows.value) {
    const v = rowOverrunRub(row)
    if (v != null) {
      sum += v
      count += 1
    }
  }
  return { sum: count ? sum : null, count }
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

const detailRow = computed(() =>
  rows.value.find((r) => r.branch_id === detailBranch.value) ||
  result.value?.rows?.find((r) => r.branch_id === detailBranch.value),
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
    const data = await api('/analytics/overview?' + query)
    if (version !== requestVersion) return
    if (region.value && !data.regions.some((r) => r.id === region.value)) {
      region.value = ''
      return
    }
    result.value = data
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
  detailBranch.value = branchId
  detailResource.value = resourceId || resources.value[0]?.resource_id || 'EL'
  drawerOpen.value = true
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
</script>

<template>
  <section class="panel overview-controls" aria-label="Настройки аналитики">
    <div class="toolbar">
      <div>
        <h2>Рейтинг и аналитика отделений</h2>
        <p class="muted">Сортируйте таблицу по заголовку нужного столбца и нажимайте на показатель или «Разбор» для детального анализа.</p>
      </div>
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
        Найти отделение
        <InputText
          type="search"
          v-model="search"
          placeholder="Название, адрес, код или регион"
          aria-label="Найти отделение"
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
        <small>Отделений в выборке</small>
        <strong>{{ rows.length }} <span v-if="rows.length !== result.rows.length" class="kpi-sub">из {{ result.rows.length }}</span></strong>
      </div>
      <div class="kpi-card" :class="{ 'kpi-danger': anomalyCount > 0 }">
        <small>Оценка ЭЭ · индекс &gt; 120</small>
        <strong>{{ anomalyCount }} <span class="kpi-sub">из {{ assessedCount }} оц.</span></strong>
      </div>
      <div class="kpi-card" :class="{ 'kpi-warning': totalOverrun.sum && totalOverrun.sum > 0 }">
        <small>Оценка перерасхода · {{ result.period }}</small>
        <strong>{{
          totalOverrun.sum === null
            ? 'Нет полной оценки'
            : money(totalOverrun.sum)
        }}</strong>
      </div>
    </div>

    <section v-if="topProblems.length" class="panel top5-panel" aria-label="ТОП-5 проблемных отделений">
      <div class="top5-head">
        <div>
          <h3>ТОП-5 по индексу энергоэффективности</h3>
          <p class="muted">Объекты с наибольшим отклонением от ориентира в текущей выборке</p>
        </div>
      </div>
      <div class="top5-grid">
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
              v-if="item.efficiency_index != null"
              :value="number(item.efficiency_index)"
              :severity="indexSeverity(item.efficiency_index)"
            />
          </div>
          <strong class="top5-name">{{ item.name }}</strong>
          <small class="top5-meta">{{ item.address || item.region_name || item.branch_id }}</small>
          <div class="top5-foot">
            <span v-if="(rowOverrunRub(item) || 0) > 0" class="top5-money">+{{ money(rowOverrunRub(item)) }}</span>
            <span v-else class="top5-cta">Открыть разбор →</span>
          </div>
        </button>
      </div>
    </section>

    <section class="panel ranking-panel" :aria-busy="loading">
      <div class="ranking-intro">
        <div>
          <p><b>Единый рейтинг отделений</b> · <span class="muted">по умолчанию отсортировано по индексу энергоэффективности (EL)</span></p>
          <small>
            Нажмите на заголовок столбца для сортировки или на число расхода для разбора причин перерасхода.
          </small>
        </div>
        <span class="count-pill">{{ sortedRows.length }}</span>
      </div>

      <div class="table-wrap">
        <table class="resource-table" aria-label="Рейтинг отделений">
          <thead>
            <tr>
              <th scope="col" class="rank-col">#</th>
              <th scope="col" class="branch-column" :aria-sort="ariaSortFor('name')">
                <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'name' }" @click="toggleSort('name')">
                  <span>Отделение</span>
                  <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('name') }}</span>
                </button>
              </th>
              <th scope="col" class="index-column" :aria-sort="ariaSortFor('efficiency_index')">
                <button
                  type="button"
                  class="th-sort-btn"
                  :class="{ active: sortKey === 'efficiency_index' }"
                  @click="toggleSort('efficiency_index')"
                >
                  <span>Индекс ЭЭ <small>ориентир 100</small></span>
                  <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('efficiency_index') }}</span>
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
                  <span>{{ resource.name }} <small>{{ unit(resource) }}</small></span>
                  <span class="sort-glyph" aria-hidden="true">{{ sortGlyph(resource.resource_id) }}</span>
                </button>
              </th>
              <th scope="col" class="priority-column" :aria-sort="ariaSortFor('overrun')">
                <button
                  type="button"
                  class="th-sort-btn"
                  :class="{ active: sortKey === 'overrun' }"
                  @click="toggleSort('overrun')"
                >
                  <span>Перерасход <small>₽ за месяц</small></span>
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
              <td class="index-column" :class="{ 'col-sorted': sortKey === 'efficiency_index' }">
                <button
                  v-if="row.efficiency_index != null"
                  type="button"
                  class="index-pill-btn"
                  :disabled="loading"
                  :aria-label="`${row.name}: индекс ЭЭ ${number(row.efficiency_index)}`"
                  @click="openDetail(row.branch_id, 'EL')"
                >
                  <Tag :value="number(row.efficiency_index)" :severity="indexSeverity(row.efficiency_index)" />
                </button>
                <span v-else class="missing-value">—</span>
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
                  :title="metric(row, resource)?.assessment_status === 'clarify_data' ? 'Требуется сверка показаний в ОПС' : undefined"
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
              <td class="priority-column" :class="{ 'col-sorted': sortKey === 'overrun' }">
                <strong v-if="rowOverrunRub(row) !== null" class="priority-money" :class="{ 'is-excess': rowOverrunRub(row) > 0 }">
                  {{ money(rowOverrunRub(row)) }}
                </strong>
                <span v-else class="missing-value">Нет оценки</span>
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
                <b>{{ search ? 'Отделения не найдены' : 'Нет доступных отделений' }}</b>
                <p>
                  {{
                    search
                      ? 'Попробуйте другое название, адрес или код ОПС.'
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
        <small>Справочная информация: погода и посещаемость не изменяют детектор и рейтинг автоматически.</small>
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
      :header="detailRow ? `${detailRow.name}` : 'Разбор отделения'"
    >
      <div v-if="detailBranch" class="drawer-body">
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
        <BranchAnalytics
          :key="`${detailBranch}:${detailResource}:${result.period}`"
          :branch="detailBranch"
          :role="role"
          :initial-period="result.period"
          :resource-id="detailResource"
          @works="handleWorksRedirect"
        />
      </div>
    </Drawer>
  </template>
  <div v-else-if="loading" class="panel" role="status">
    Загружаю сводку отделений…
  </div>
</template>

<style scoped src="./analytics.css"></style>
