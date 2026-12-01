<script setup>
import { computed, onActivated, ref, watch } from 'vue'
import Button from 'primevue/button'
import Drawer from 'primevue/drawer'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Tag from 'primevue/tag'
import AppIcon from '../../components/AppIcon.vue'
import BranchAnalytics from '../analytics/BranchAnalytics.vue'
import { electricityDeviationLabel, electricityDeviationStatus, loadElectricityDeviations } from '../analytics/electricityDeviations'
import { api, money, number, resourceTitle, shiftPeriod, unitLabel } from '../../api'
import { ariaSortState, buildVisiblePages, nextSortState, sortGlyphFor } from '../../tableUtils'
import NetworkMap from './NetworkMap.vue'
import { indexSeverity, indexTone, kinds, withElectricityDeviations } from './networkMetrics'

const props = defineProps({ account: Object, branch: Object, catalog: Object })
const emit = defineEmits(['open-branch', 'metering', 'works', 'context'])

const objectDashboard = computed(() => props.account.role === 'branch_manager')
const lockedRegion = props.account.region_id || ''
const lockedCity = props.account.city_id || ''

const region = ref(lockedRegion)
const city = ref(lockedCity)
const kind = ref('')
const period = ref('2026-10')
const resource = ref('EL')
const sortKey = ref('index')
const sortDir = ref('desc')
const page = ref(1)
const pageSize = 10
const search = ref('')
const report = ref(null)
const objectReport = ref(null)
const viewport = ref(null)
const networkMapRef = ref(null)
const works = ref([])
const error = ref('')
const deviationError = ref(false)
const loading = ref(true)
const refresh = ref(0)
const inspection = ref(null)
const inspectionOpen = ref(false)

const resources = computed(() => props.catalog?.resources || [])
const unit = computed(() => {
  const item = resources.value.find((entry) => entry.resource_id === resource.value)
  return unitLabel(item?.unit_label || item?.unit || report.value?.unit, resource.value)
})
const activeResourceName = computed(() => resourceTitle(resource.value))
const regionName = computed(
  () => report.value?.regions.find((area) => area.id === region.value)?.name || props.branch?.region_name || '',
)
const cityName = computed(() => report.value?.cities.find((area) => area.id === city.value)?.name || '')
const tableTitle = computed(
  () =>
    ({
      region: 'Рейтинг регионов',
      city: 'Рейтинг населённых пунктов',
      object: 'Рейтинг объектов',
    })[report.value?.level] || 'Рейтинг',
)

const regionOptions = computed(() => [
  { id: '__all__', name: 'Все регионы' },
  ...(report.value?.regions || []),
])
const regionSelect = computed({
  get: () => region.value || '__all__',
  set: (v) => chooseRegion(v === '__all__' ? '' : v),
})
const cityOptions = computed(() => [
  { id: '__all__', name: 'Все' },
  ...(report.value?.cities || []),
])
const citySelect = computed({
  get: () => city.value || '__all__',
  set: (v) => {
    city.value = v === '__all__' ? '' : v
  },
})
const kindOptions = computed(() => [
  { id: '__all__', label: 'Все типы объектов' },
  ...Object.entries(kinds).map(([id, label]) => ({ id, label })),
])
const kindSelect = computed({
  get: () => kind.value || '__all__',
  set: (v) => {
    kind.value = v === '__all__' ? '' : v
  },
})
const workLabels = {
  requested: 'Ожидает назначения',
  assigned: 'Назначена',
  in_progress: 'В работе',
  completed: 'Завершена',
  cancelled: 'Отменена',
}
const workSeverities = {
  requested: 'warn',
  assigned: 'info',
  in_progress: 'contrast',
  completed: 'success',
  cancelled: 'secondary',
}

const sorted = computed(() => {
  const key = sortKey.value
  const dir = sortDir.value === 'asc' ? 1 : -1
  const term = search.value.trim().toLocaleLowerCase('ru')
  return [...(report.value?.rows || [])]
    .filter(
      (row) =>
        !term ||
        `${row.name} ${row.id} ${row.address || ''} ${kinds[row.kind] || ''}`
          .toLocaleLowerCase('ru')
          .includes(term),
    )
    .sort((a, b) => {
      if (key === 'name') {
        return a.name.localeCompare(b.name, 'ru') * dir || a.id.localeCompare(b.id)
      }
      if (a[key] == null || b[key] == null) {
        return (a[key] == null) - (b[key] == null) || a.name.localeCompare(b.name, 'ru')
      }
      const diff = (Number(a[key]) - Number(b[key])) * dir
      return diff || a.name.localeCompare(b.name, 'ru')
    })
})

const pageCount = computed(() => Math.max(1, Math.ceil(sorted.value.length / pageSize)))
const paged = computed(() => sorted.value.slice((page.value - 1) * pageSize, page.value * pageSize))
const pageRangeText = computed(() => {
  if (!sorted.value.length) return '0 из 0'
  const start = (page.value - 1) * pageSize + 1
  const end = Math.min(page.value * pageSize, sorted.value.length)
  return `${start}–${end} из ${sorted.value.length}`
})
const visiblePages = computed(() => buildVisiblePages(page.value, pageCount.value))

watch([period, resource, region, city, kind, search, sortKey, sortDir], () => {
  page.value = 1
})
watch(pageCount, (next) => {
  if (page.value > next) page.value = next
})

function toggleSort(key) {
  const next = nextSortState(sortKey.value, sortDir.value, key, ['name'])
  sortKey.value = next.key
  sortDir.value = next.dir
  page.value = 1
}

const ariaSortFor = (key) => ariaSortState(sortKey.value, sortDir.value, key)
const sortGlyph = (key) => sortGlyphFor(sortKey.value, sortDir.value, key)

const mapObjects = computed(() => objectReport.value?.rows || report.value?.rows || [])
const regionNames = computed(() =>
  Object.fromEntries((report.value?.regions || []).map((item) => [item.id, item.name])),
)
const cityNames = computed(() =>
  Object.fromEntries((objectReport.value?.cities || report.value?.cities || []).map((item) => [item.id, item.name])),
)

const visibleProblemList = computed(() => {
  const all = report.value?.problems || []
  if (!viewport.value?.visibleIds) return all
  const visible = new Set(viewport.value.visibleIds)
  return all.filter((item) => visible.has(item.id || item.branch_id))
})

const problems = computed(() =>
  [...visibleProblemList.value].sort((a, b) => Number(b.index) - Number(a.index)).slice(0, 6),
)

const viewportFiltered = computed(() =>
  Boolean(viewport.value && viewport.value.totalCount > 0 && viewport.value.visibleCount < viewport.value.totalCount),
)

const hasTerritoryFilter = computed(() => Boolean((!lockedRegion && region.value) || (!lockedCity && city.value) || kind.value))

function emitContext() {
  emit('context', {
    branch_id:
      inspectionOpen.value && inspection.value?.branch
        ? inspection.value.branch
        : objectDashboard.value
          ? props.branch?.branch_id || ''
          : '',
    resource_id: resource.value,
    period: period.value,
    region_id: region.value,
    city_id: city.value,
    kind: kind.value,
    scope_label: [region.value ? regionName.value : '', city.value ? cityName.value : '', kinds[kind.value]].filter(Boolean).join(', '),
  })
}

watch(
  [inspectionOpen, inspection, objectDashboard, () => props.branch?.branch_id, resource, period, region, city, kind, regionName, cityName],
  emitContext,
  { immediate: true },
)

onActivated(() => {
  emitContext()
  if (report.value) refresh.value++
})

watch([region, city, kind], () => {
  viewport.value = null
})

watch(
  [period, resource, region, city, kind, refresh],
  async (_, __, onCleanup) => {
    if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(period.value)) {
      loading.value = false
      error.value = 'Укажите месяц в формате ГГГГ-ММ.'
      return
    }
    const request = new AbortController()
    onCleanup(() => request.abort())
    const query = new URLSearchParams({ period: period.value, resource_id: resource.value })
    if (region.value) query.set('region_id', region.value)
    if (city.value) query.set('city_id', city.value)
    if (kind.value) query.set('kind', kind.value)
    if (objectDashboard.value) query.set('level', 'object')
    loading.value = true
    error.value = ''
    try {
      const needObjectMap = !objectDashboard.value && !city.value
      const objectQuery = new URLSearchParams(query)
      objectQuery.set('level', 'object')
      const previousPeriod = shiftPeriod(period.value, -1)
      const [next, nextObjects, nextWorks, currentEstimates, previousEstimates] = await Promise.all([
        api(`/analytics/network?${query}`, { signal: request.signal }),
        needObjectMap ? api(`/analytics/network?${objectQuery}`, { signal: request.signal }) : null,
        objectDashboard.value ? api('/works', { signal: request.signal }).catch(() => []) : [],
        loadElectricityDeviations(period.value, { signal: request.signal }).catch(() => null),
        previousPeriod ? loadElectricityDeviations(previousPeriod, { signal: request.signal }).catch(() => ({})) : {},
      ])
      if (request.signal.aborted) return
      const withEstimates = withElectricityDeviations(next, nextObjects || next, currentEstimates || {}, previousEstimates)
      report.value = withEstimates.report
      objectReport.value = { ...(nextObjects || next), rows: withEstimates.objects }
      deviationError.value = currentEstimates === null
      works.value = nextWorks.filter((work) => work.branch_id === props.branch?.branch_id)
    } catch (e) {
      if (!request.signal.aborted) error.value = e.message
    } finally {
      if (!request.signal.aborted) loading.value = false
    }
  },
  { immediate: true },
)

function chooseRegion(id) {
  viewport.value = null
  region.value = id
  city.value = lockedCity
}

function resetTerritory() {
  viewport.value = null
  region.value = lockedRegion
  city.value = lockedCity
  kind.value = ''
  search.value = ''
}

function stepMonth(delta) {
  const next = shiftPeriod(period.value, delta)
  if (next) period.value = next
}

function select(row) {
  if (row.branch_id) {
    inspect(row)
  } else if (report.value?.level === 'region') {
    chooseRegion(row.region_id)
  } else {
    city.value = row.city_id
  }
}

function inspect(row) {
  inspection.value = { branch: row.branch_id, period: period.value, row }
  inspectionOpen.value = true
}

function openBranchFromDrawer() {
  const id = inspection.value?.branch
  if (!id) return
  inspectionOpen.value = false
  emit('open-branch', id)
}

function openMeteringFromDrawer() {
  const id = inspection.value?.branch
  if (!id) return
  inspectionOpen.value = false
  emit('metering', id, resource.value, period.value)
}

function openWorks(id) {
  inspectionOpen.value = false
  emit('works', id)
}

function amount(value, suffix) {
  return value == null ? '—' : `${number(value)} ${suffix}`
}

function summaryIndexCardClass(index) {
  const tone = indexTone(index)
  if (tone === 'efficient') return 'kpi-success'
  if (tone === 'elevated') return 'kpi-warning'
  if (tone === 'excess') return 'kpi-danger'
  return ''
}

function formatTrend(change) {
  if (change == null) return '—'
  const num = Number(change)
  const sign = num > 0 ? '+' : ''
  return `${sign}${number(change)} п. п.`
}

function trendTone(change) {
  if (change == null) return 'missing'
  const num = Number(change)
  if (num > 0.01) return 'excess'
  if (num < -0.01) return 'efficient'
  return ''
}
</script>

<template>
  <section class="network-dashboard" aria-label="Обзор сети">
    <div class="network-toolbar panel">
      <div class="territory-bar">
        <nav v-if="!objectDashboard" class="territory-path" aria-label="Текущая территория">
          <button
            v-if="!lockedRegion && region"
            type="button"
            class="crumb-link"
            @click="chooseRegion('')"
          >
            Вся сеть
          </button>
          <span v-else-if="!lockedRegion" class="crumb-current">Вся сеть</span>
          <template v-if="regionName && region">
            <span v-if="!lockedRegion" class="crumb-sep" aria-hidden="true">/</span>
            <button
              v-if="city && !lockedCity"
              type="button"
              class="crumb-link"
              @click="city = ''"
            >
              {{ regionName }}
            </button>
            <span v-else class="crumb-current">{{ regionName }}</span>
          </template>
          <template v-if="cityName && city">
            <span class="crumb-sep" aria-hidden="true">/</span>
            <span class="crumb-current">{{ cityName }}</span>
          </template>
        </nav>
        <div v-else class="territory-path">
          <Tag value="Объект" severity="info" />
          <strong>{{ branch?.name || 'Объект' }}</strong>
        </div>

        <button
          v-if="!objectDashboard && hasTerritoryFilter"
          type="button"
          class="quiet-button reset-btn"
          @click="resetTerritory"
        >
          <AppIcon name="refresh" :size="14" />
          Сбросить срез
        </button>
      </div>

      <div class="network-filters">
        <div v-if="!objectDashboard && !lockedRegion" class="filter-field">
          <span class="filter-label">Регион</span>
          <Select
            v-model="regionSelect"
            :options="regionOptions"
            optionLabel="name"
            optionValue="id"
            filter
            filterPlaceholder="Поиск региона"
            emptyFilterMessage="Регионы не найдены"
            aria-label="Регион"
          />
        </div>
        <div v-if="!objectDashboard && region && !lockedCity" class="filter-field">
          <span class="filter-label">Населённый пункт</span>
          <Select
            v-model="citySelect"
            :options="cityOptions"
            optionLabel="name"
            optionValue="id"
            filter
            filterPlaceholder="Поиск города"
            emptyFilterMessage="Населённые пункты не найдены"
            aria-label="Населённый пункт"
          />
        </div>
        <div v-if="!objectDashboard" class="filter-field">
          <span class="filter-label">Тип объекта</span>
          <Select
            v-model="kindSelect"
            :options="kindOptions"
            optionLabel="label"
            optionValue="id"
            aria-label="Тип объекта"
          />
        </div>
        <label class="period-field">
          Месяц
          <div class="month-stepper">
            <Button
              type="button"
              severity="secondary"
              outlined
              aria-label="Предыдущий месяц"
              @click="stepMonth(-1)"
            >
              <AppIcon name="arrowLeft" :size="15" />
            </Button>
            <input v-model="period" type="month" aria-label="Месяц" required />
            <Button
              type="button"
              severity="secondary"
              outlined
              aria-label="Следующий месяц"
              @click="stepMonth(1)"
            >
              <AppIcon name="arrowRight" :size="15" />
            </Button>
          </div>
        </label>
        <div class="filter-field">
          <span class="filter-label">Ресурс</span>
          <Select
            v-model="resource"
            :options="resources"
            optionLabel="name"
            optionValue="resource_id"
            aria-label="Ресурс (расход и затраты)"
          />
        </div>
      </div>
    </div>

    <div v-if="error" class="notice notice-error network-error" role="alert">
      <span>{{ error }}</span>
      <Button type="button" label="Повторить" size="small" severity="secondary" outlined @click="refresh++" />
    </div>
    <p v-else-if="loading" class="network-state panel" role="status">Загружаем данные сети за {{ period }}…</p>
    <p v-else-if="!report?.summary.object_count" class="network-state panel">По выбранным фильтрам нет доступных объектов.</p>

    <template v-else>
      <div v-if="deviationError" class="notice notice-error network-error" role="alert">
        <span>Не удалось загрузить отклонения расхода электричества.</span>
        <Button type="button" label="Повторить" size="small" severity="secondary" outlined @click="refresh++" />
      </div>
      <div class="kpi-grid network-kpi-grid" aria-label="Сводка по выбранным объектам">
        <div class="kpi-card">
          <small class="network-kpi-label">Расход · {{ activeResourceName }}</small>
          <strong class="network-kpi-value">{{ report.summary.quantity == null ? '—' : number(report.summary.quantity) }}</strong>
          <small v-if="report.summary.quantity != null">
            {{ unit }}<template v-if="report.summary.object_count > 1"> · {{ report.summary.quantity_count }} из {{ report.summary.object_count }} объектов</template>
          </small>
          <small v-else>Нет данных о расходе</small>
        </div>

        <div class="kpi-card">
          <small class="network-kpi-label">Затраты · {{ activeResourceName }}</small>
          <strong class="network-kpi-value">{{ report.summary.cost_rub == null ? '—' : money(report.summary.cost_rub) }}</strong>
          <small v-if="report.summary.cost_rub == null">Нет данных о затратах</small>
          <small v-else-if="report.summary.object_count > 1">{{ report.summary.cost_count }} из {{ report.summary.object_count }} объектов</small>
        </div>

        <template v-if="report.summary.assessed_count">
          <div class="kpi-card" :class="summaryIndexCardClass(report.summary.index)">
            <small class="network-kpi-label">Электричество к прогнозу</small>
            <strong class="network-kpi-value">{{ electricityDeviationLabel(report.summary.index) }}</strong>
            <div class="network-kpi-comparison">
              <small>Факт {{ amount(report.summary.actual_kwh, 'кВт·ч') }}</small>
              <small>Прогноз {{ amount(report.summary.expected_kwh, 'кВт·ч') }}</small>
            </div>
            <small v-if="report.summary.object_count > 1">Оценены {{ report.summary.assessed_count }} из {{ report.summary.object_count }} объектов</small>
          </div>
          <div class="kpi-card" :class="{ 'kpi-danger': report.summary.anomaly_count > 0 }">
            <small class="network-kpi-label">Превышения по электричеству</small>
            <strong class="network-kpi-value">{{ report.summary.anomaly_count }}</strong>
            <small>Выше прогноза более чем на 20%</small>
            <small v-if="report.summary.excess_cost_rub" class="network-kpi-cost">Перерасход · {{ money(report.summary.excess_cost_rub) }}</small>
            <small v-if="report.summary.priced_anomaly_count < report.summary.anomaly_count">
              Оценка в рублях для {{ report.summary.priced_anomaly_count }} из {{ report.summary.anomaly_count }}
            </small>
          </div>
        </template>
        <div v-else class="kpi-card network-kpi-empty">
          <small class="network-kpi-label">Электричество к прогнозу</small>
          <strong class="network-kpi-value">{{ deviationError ? 'Оценка недоступна' : 'Пока нет прогноза' }}</strong>
          <small v-if="!deviationError">Для сравнения нужна полная история за базовый год и пригодные данные за выбранный месяц.</small>
        </div>
      </div>

      <template v-if="objectDashboard">
        <div class="panel object-actions-bar" v-if="branch">
          <Button label="Карточка объекта" outlined @click="emit('open-branch', branch.branch_id)" />
          <Button
            v-if="account.can_record"
            label="Внести показание"
            @click="emit('metering', branch.branch_id, resource, period)"
          />
          <Button label="Все заявки" outlined @click="openWorks(branch.branch_id)" />
        </div>

        <div class="network-facility-grid">
          <div class="panel facility-analytics-panel">
            <div class="toolbar">
              <h2>Разбор расхода и ориентиры</h2>
              <Tag :value="activeResourceName" severity="info" />
            </div>
            <BranchAnalytics
              v-if="branch"
              :key="`${branch.branch_id}:${resource}:${period}`"
              :branch="branch.branch_id"
              :initial-period="period"
              :resource-id="resource"
              :role="account.role"
              @works="openWorks(branch.branch_id)"
            />
          </div>

          <div class="facility-side-col">
            <article class="panel network-map-panel">
              <div class="toolbar">
                <h2>Расположение объекта</h2>
              </div>
              <NetworkMap
                single-object
                :level="report.level"
                :region="branch?.region_id || ''"
                :rows="mapObjects"
                :unit="unit"
              />
            </article>

            <article class="panel network-object-works">
              <div class="toolbar">
                <h2>Работы по объекту</h2>
                <button type="button" class="quiet-button" @click="openWorks(branch.branch_id)">
                  Открыть все
                </button>
              </div>
              <ul v-if="works.length" class="network-works">
                <li v-for="work in works.slice(0, 6)" :key="work.work_id">
                  <div class="work-item-main">
                    <span>{{ work.title || 'Проверка потребления' }}</span>
                    <small v-if="work.due_date">Срок: {{ work.due_date }}</small>
                  </div>
                  <Tag :value="workLabels[work.status] || work.status" :severity="workSeverities[work.status] || 'secondary'" />
                </li>
              </ul>
              <p v-else class="muted">Заявок по объекту пока нет.</p>
              <p v-if="report.rows.some((row) => row.data_source?.startsWith('synthetic_'))" class="network-data-note">
                Демонстрационные данные объекта.
              </p>
            </article>
          </div>
        </div>
      </template>

      <template v-else>
        <div class="network-body">
          <article class="network-map-panel panel">
            <div class="map-card-head">
              <h2>Карта сети</h2>
              <span v-if="resource !== 'EL'" class="index-basis-note">
                Раскраска и сигналы по электричеству
              </span>
            </div>
            <NetworkMap
              ref="networkMapRef"
              :level="report.level"
              :region="region"
              :rows="report.rows"
              :object-rows="mapObjects"
              :region-names="regionNames"
              :city-names="cityNames"
              :unit="unit"
              :selected-id="inspectionOpen ? inspection?.branch : ''"
              @select="select"
              @viewport-change="viewport = $event"
            />
            <p class="network-data-note">Демонстрационные данные. Координаты объектов условные. Границы Natural Earth.</p>
          </article>

          <aside class="network-problems panel">
            <div class="toolbar network-problems-heading">
              <h2>Превышения по электричеству</h2>
              <Tag v-if="problems.length" :value="String(visibleProblemList.length)" severity="danger" />
            </div>
            <p v-if="viewportFiltered" class="viewport-sync-note">
              На видимом участке карты · всего по срезу {{ report.problems?.length || 0 }}
            </p>
            <div v-if="!problems.length" class="viewport-empty">
              <p class="muted">
                {{
                  viewportFiltered && report.problems?.length
                    ? `На видимом участке карты нет превышений более чем на 20% (всего в выборке: ${report.problems.length}).`
                    : report.summary.assessed_count
                      ? 'Среди оценённых объектов нет превышений более чем на 20%.'
                      : 'Недостаточно данных для оценки объектов в выборке.'
                }}
              </p>
              <button
                v-if="viewportFiltered && report.problems?.length"
                type="button"
                class="quiet-button"
                @click="networkMapRef?.resetView()"
              >
                Показать всю выборку на карте
              </button>
            </div>
            <ul v-else class="problem-list">
              <li v-for="item in problems" :key="item.id" class="problem-item">
                <button type="button" class="problem-card-btn" @click="inspect(item)">
                  <div class="problem-top">
                    <span class="problem-title">{{ item.name }}</span>
                    <Tag :value="electricityDeviationLabel(item.index)" severity="danger" />
                  </div>
                  <div v-if="item.address" class="problem-address">{{ item.address }}</div>
                  <div class="problem-meta">
                    <span>{{ amount(item.actual_kwh, 'кВт·ч') }} при ожидаемых {{ amount(item.expected_kwh, 'кВт·ч') }}</span>
                    <strong v-if="item.excess_cost_rub" class="problem-cost">
                      Перерасход электричества · {{ money(item.excess_cost_rub) }}
                    </strong>
                  </div>
                  <span class="problem-cta">
                    {{ account.can_request ? 'Разобрать отклонение →' : 'Открыть аналитику →' }}
                  </span>
                </button>
              </li>
            </ul>
          </aside>
        </div>

        <article class="network-ranking panel">
          <div class="network-ranking-heading">
            <div class="ranking-title-group">
              <h2>{{ tableTitle }}</h2>
              <span class="count-pill">{{ sorted.length }}</span>
            </div>
            <div class="ranking-controls">
              <InputText
                v-model="search"
                type="search"
                placeholder="Название, адрес или код"
                aria-label="Поиск в рейтинге"
              />
            </div>
          </div>

          <p v-if="!sorted.length" class="muted">Совпадений по фильтру не найдено.</p>
          <div v-else class="network-table-scroll" tabindex="0" aria-label="Таблица рейтинга">
            <table>
              <thead>
                <tr>
                  <th scope="col" class="rank-col">#</th>
                  <th scope="col" :aria-sort="ariaSortFor('name')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'name' }" @click="toggleSort('name')">
                      <span>Название</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('name') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('index')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'index' }" @click="toggleSort('index')">
                      <span>Электричество <small>к ожидаемому</small></span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('index') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('quantity')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'quantity' }" @click="toggleSort('quantity')">
                      <span>Расход <small>{{ activeResourceName }}</small></span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('quantity') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('cost_rub')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'cost_rub' }" @click="toggleSort('cost_rub')">
                      <span>Затраты</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('cost_rub') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('quantity_per_m2')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'quantity_per_m2' }" @click="toggleSort('quantity_per_m2')">
                      <span>На м²</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('quantity_per_m2') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('assessed_count')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'assessed_count' }" @click="toggleSort('assessed_count')">
                      <span>Объектов оценено</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('assessed_count') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('index_change')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'index_change' }" @click="toggleSort('index_change')">
                      <span>К прошлому месяцу</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('index_change') }}</span>
                    </button>
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(row, idx) in paged"
                  :key="row.id"
                  class="clickable-row"
                  :class="{ 'row-selected': inspectionOpen && inspection?.branch === row.id }"
                  @click="select(row)"
                >
                  <td class="rank-col">
                    <span class="rank-number" :class="{ 'first-rank': (page - 1) * pageSize + idx === 0 }">
                      {{ (page - 1) * pageSize + idx + 1 }}
                    </span>
                  </td>
                  <td class="name-col">
                    <button type="button" class="network-link" @click.stop="select(row)">{{ row.name }}</button>
                    <small v-if="row.kind">{{ kinds[row.kind] || row.kind }}</small>
                    <small v-if="row.address" class="row-address">{{ row.address }}</small>
                  </td>
                  <td :class="{ 'col-sorted': sortKey === 'index' }">
                    <Tag
                      :value="row.index == null ? electricityDeviationStatus(row.deviationStatus) : electricityDeviationLabel(row.index)"
                      :severity="indexSeverity(row.index)"
                    />
                    <small v-if="row.anomaly_count">{{ row.anomaly_count }} с превышением</small>
                  </td>
                  <td :class="{ 'col-sorted': sortKey === 'quantity' }">
                    {{ amount(row.quantity, unit) }}
                    <small v-if="row.quantity_count !== row.object_count">{{ row.quantity_count }} из {{ row.object_count }}</small>
                  </td>
                  <td :class="{ 'col-sorted': sortKey === 'cost_rub' }">
                    {{ row.cost_rub == null ? '—' : money(row.cost_rub) }}
                    <small v-if="row.cost_count !== row.object_count">{{ row.cost_count }} из {{ row.object_count }}</small>
                  </td>
                  <td :class="{ 'col-sorted': sortKey === 'quantity_per_m2' }">{{ amount(row.quantity_per_m2, unit) }}</td>
                  <td :class="{ 'col-sorted': sortKey === 'assessed_count' }">{{ row.assessed_count }} из {{ row.object_count }}</td>
                  <td :class="{ 'col-sorted': sortKey === 'index_change' }">
                    <span class="trend-value" :class="trendTone(row.index_change)">{{ formatTrend(row.index_change) }}</span>
                    <small v-if="row.comparable_count">{{ row.comparable_count }} сопоставлено</small>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-if="sorted.length > pageSize" class="table-pagination">
            <small class="muted">Показано {{ pageRangeText }}</small>
            <div class="pagination-controls" role="navigation" aria-label="Страницы таблицы рейтинга">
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
          <p class="network-data-note">
            Ожидаемый расход электричества рассчитан по истории объекта с учётом отопления, погоды и режима работы.
            Для территории сравниваются суммы факта и ожидаемого расхода по оценённым объектам. Динамика в п. п. учитывает объекты с оценкой за оба месяца.
            Денежная оценка для превышений более чем на 20% равна объёму сверх ожидаемого, умноженному на среднюю цену кВт·ч за месяц.
          </p>
        </article>
      </template>
    </template>

    <Drawer
      v-model:visible="inspectionOpen"
      position="right"
      class="app-drawer"
      :header="inspection?.row?.name || 'Разбор объекта'"
      @hide="inspection = null"
    >
      <div v-if="inspection" class="network-drawer-body">
        <div class="drawer-meta-bar">
          <Tag
            v-if="inspection.row?.index != null"
            :value="`Электричество ${electricityDeviationLabel(inspection.row.index)} к ожидаемому`"
            :severity="indexSeverity(inspection.row.index)"
          />
          <Tag
            v-if="inspection.row?.kind"
            :value="kinds[inspection.row.kind] || inspection.row.kind"
            severity="secondary"
          />
        </div>
        <div class="drawer-quick-links">
          <button type="button" class="quiet-button" @click="openBranchFromDrawer">
            <AppIcon name="building" :size="15" />
            Карточка объекта
          </button>
          <button type="button" class="quiet-button" @click="openMeteringFromDrawer">
            <AppIcon name="bolt" :size="15" />
            Открыть учёт
          </button>
          <button v-if="account.role !== 'federal_manager'" type="button" class="quiet-button" @click="openWorks(inspection.branch)">
            <AppIcon name="clipboard" :size="15" />
            Заявки объекта
          </button>
        </div>
        <BranchAnalytics
          :key="`${inspection.branch}:${inspection.period}`"
          :branch="inspection.branch"
          :initial-period="inspection.period"
          resource-id="EL"
          :role="account.role"
          @works="openWorks(inspection.branch)"
        />
      </div>
    </Drawer>
  </section>
</template>

<style scoped>
.network-dashboard {
  display: grid;
  gap: 16px;
  min-width: 0;
}
.network-dashboard .panel {
  margin: 0;
}
.network-toolbar,
.network-map-panel,
.network-problems,
.network-ranking,
.facility-analytics-panel,
.network-object-works,
.object-actions-bar,
.network-state {
  padding: 18px;
  min-width: 0;
}
.territory-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 14px;
  margin-bottom: 14px;
}
.territory-path {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 8px;
  align-items: center;
  font-size: 14px;
}
.crumb-link {
  padding: 3px 10px;
  border: 1px solid var(--stroke);
  border-radius: 999px;
  background: var(--blue-soft);
  color: var(--accent);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.crumb-link:hover {
  background: var(--blue-selected);
}
.crumb-current {
  font-weight: 700;
  color: var(--ink);
}
.crumb-sep {
  color: var(--muted);
}
.network-filters {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 185px), 1fr));
  gap: 12px;
  align-items: end;
}
.network-filters label,
.filter-field {
  display: grid;
  gap: 6px;
  min-width: 0;
  margin: 0;
}
.filter-label {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
}
.month-stepper {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: 6px;
  align-items: center;
}
.month-stepper :deep(.p-button) {
  min-width: 38px;
  height: 40px;
  padding: 0 10px;
  margin: 0;
}
.month-stepper input {
  min-width: 0;
  width: 100%;
}
.network-error {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.network-kpi-grid {
  margin: 0;
  grid-template-columns: repeat(4, minmax(0, 1fr));
}
.network-kpi-grid .kpi-card small {
  display: block;
}
.network-kpi-label {
  color: var(--muted);
  font-weight: 650;
}
.network-kpi-value {
  font-size: clamp(20px, 1.8vw, 26px);
  overflow-wrap: normal;
  margin-bottom: 4px;
}
.network-kpi-comparison {
  margin-bottom: 4px;
  font-variant-numeric: tabular-nums;
}
.network-kpi-cost {
  margin-top: 6px;
}
.network-kpi-empty {
  grid-column: span 2;
}
.network-body {
  display: grid;
  grid-template-columns: minmax(0, 2.05fr) minmax(280px, 1fr);
  align-items: start;
  gap: 16px;
}
.map-card-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}
.map-card-head h2,
.network-problems h2,
.network-ranking-heading h2 {
  margin: 0;
}
.network-problems-heading {
  flex-wrap: nowrap;
  align-items: flex-start;
}
.network-problems-heading h2 {
  font-size: 19px;
  line-height: 1.25;
}
.index-basis-note {
  padding: 3px 9px;
  border-radius: 999px;
  background: var(--blue-soft);
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
}
.network-data-note {
  margin: 10px 0 0;
  color: var(--muted);
  font-size: 12px;
}
.problem-list {
  display: grid;
  gap: 10px;
  list-style: none;
  margin: 0;
  padding: 0;
}
.problem-card-btn {
  display: grid;
  gap: 6px;
  width: 100%;
  padding: 12px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
  color: var(--ink);
  text-align: left;
  font: inherit;
  cursor: pointer;
  transition: border-color .15s ease, background .15s ease;
}
.problem-card-btn:hover {
  border-color: #93a9ff;
  background: var(--blue-soft);
}
.problem-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.problem-title {
  font-weight: 650;
  font-size: 14px;
  line-height: 1.3;
}
.problem-meta {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 4px 10px;
  color: var(--muted);
  font-size: 12.5px;
  font-variant-numeric: tabular-nums;
}
.problem-cost {
  color: var(--danger-ink);
}
.problem-cta {
  color: var(--accent);
  font-size: 12.5px;
  font-weight: 600;
}
.network-ranking-heading {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 16px;
  margin-bottom: 14px;
}
.ranking-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
}
.count-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 22px;
  padding: 0 8px;
  border-radius: 999px;
  background: var(--blue-soft);
  color: var(--accent);
  font-size: 12px;
  font-weight: 700;
}
.ranking-controls {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.ranking-controls :deep(.p-inputtext) {
  width: 235px;
  min-width: min(100%, 210px);
}
.ranking-controls :deep(.p-select) {
  width: 215px;
  min-width: 195px;
}
.network-table-scroll {
  max-width: 100%;
  overflow-x: auto;
}
.network-ranking table {
  width: 100%;
  min-width: 760px;
  font-variant-numeric: tabular-nums;
}
.rank-col {
  width: 44px;
  text-align: center;
}
.rank-number {
  width: 26px;
  height: 26px;
  display: inline-grid;
  place-items: center;
  border-radius: 50%;
  background: var(--surface-soft);
  font-size: 12.5px;
  font-weight: 650;
}
.first-rank {
  background: var(--blue-selected);
  color: var(--accent);
}
.th-sort-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  width: 100%;
  padding: 2px 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 12px;
  text-align: left;
  cursor: pointer;
}
.th-sort-btn:hover,
.th-sort-btn.active {
  color: var(--accent);
}
.th-sort-btn span small {
  display: block;
  font-weight: 500;
  font-size: 11px;
  color: var(--muted);
}
.sort-glyph {
  flex: 0 0 auto;
  font-size: 11px;
  opacity: 0.72;
}
.th-sort-btn.active .sort-glyph {
  opacity: 1;
}
.col-sorted {
  background: rgba(240, 244, 255, .55);
}
.table-pagination {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 16px;
  padding: 12px 0 4px;
  border-top: 1px solid var(--stroke);
  margin-top: 8px;
}
.pagination-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}
.page-num-btn {
  min-width: 30px;
  height: 30px;
  padding: 0 8px;
  border: 1px solid var(--control-stroke);
  border-radius: 8px;
  background: var(--surface);
  color: var(--ink);
  font: inherit;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.page-num-btn:hover {
  border-color: #93a9ff;
  background: var(--blue-soft);
}
.page-num-btn.active {
  border-color: var(--action);
  background: var(--action);
  color: #fff;
}
.page-ellipsis {
  padding: 0 4px;
  color: var(--muted);
}
.clickable-row {
  cursor: pointer;
}
.clickable-row:hover td {
  background: var(--surface-soft);
}
.network-ranking td.name-col {
  color: var(--ink);
  font-size: 14px;
  font-weight: 600;
}
.network-ranking .row-address {
  color: var(--muted);
  font-weight: 400;
}
.viewport-sync-note {
  margin: 0 0 10px;
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
}
.viewport-empty {
  display: grid;
  gap: 8px;
  justify-items: start;
}
.problem-address {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.3;
}
.network-ranking small {
  margin-top: 2px;
  font-size: 12px;
}
.row-selected td {
  background: var(--blue-soft);
}
.network-link {
  padding: 0;
  border: 0;
  background: transparent;
  text-align: left;
  color: var(--accent);
  font: inherit;
  font-weight: 650;
  cursor: pointer;
}
.network-link:hover {
  text-decoration: underline;
}
.trend-value {
  font-weight: 650;
}
.trend-value.excess {
  color: var(--danger-ink);
}
.trend-value.efficient {
  color: var(--success-ink);
}
.trend-value.missing {
  color: var(--muted);
  font-weight: 400;
}
.object-actions-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.network-facility-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(300px, 1fr);
  align-items: start;
  gap: 16px;
}
.facility-side-col {
  display: grid;
  gap: 16px;
  min-width: 0;
}
.network-works {
  list-style: none;
  margin: 0;
  padding: 0;
}
.network-works li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 0;
  border-bottom: 1px solid var(--stroke);
}
.network-works li:last-child {
  border-bottom: 0;
}
.work-item-main {
  min-width: 0;
  font-size: 13.5px;
  font-weight: 600;
}
.network-drawer-body {
  display: grid;
  gap: 14px;
}
.drawer-meta-bar,
.drawer-quick-links {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
@media (max-width: 1080px) {
  .network-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .network-body,
  .network-facility-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (max-width: 480px) {
  .network-kpi-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .network-kpi-empty {
    grid-column: auto;
  }
}
@media (max-width: 600px) {
  .ranking-controls,
  .ranking-controls :deep(.p-inputtext),
  .ranking-controls :deep(.p-select) {
    width: 100%;
  }
}
</style>
