<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Drawer from 'primevue/drawer'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import SelectButton from 'primevue/selectbutton'
import Tag from 'primevue/tag'
import { api, money, number, resourceTitle } from '../../api'
import AppIcon from '../../components/AppIcon.vue'
import RankingBarChart from '../../components/charts/RankingBarChart.vue'
import BranchAnalytics from './BranchAnalytics.vue'

const props = defineProps(['branches', 'role', 'catalog', 'scopeId'])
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
const validIDs = new Set(catalogResources.map((resource) => resource.resource_id))
const period = ref(saved.period || '2026-10')
const region = ref(saved.region || '')
const selected = ref(
  Array.isArray(saved.resources)
    ? saved.resources.filter((id) => validIDs.has(id))
    : validIDs.has('water')
      ? ['water']
      : catalogResources.slice(0, 1).map((r) => r.resource_id),
)
const mode = ref(
  ['quantity', 'per_m2', 'per_visitor'].includes(saved.mode) ? saved.mode : 'quantity',
)
const search = ref(saved.search || '')
const result = ref(null),
  loading = ref(false),
  error = ref(''),
  updated = ref('')
const detailBranch = ref(''),
  detailResource = ref('water'),
  drawerOpen = ref(false),
  chartFocus = ref('priority')

let requestVersion = 0
watch([drawerOpen,detailBranch,detailResource,selected,period], () => emit('context', {branch_id:drawerOpen.value?detailBranch.value:"",resource_id:drawerOpen.value?detailResource.value:(selected.value.length===1?selected.value[0]:''),period:period.value}), {immediate:true,deep:true})
const order = ['water', 'EL', 'HEAT', 'GAS']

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

const rows = computed(() => {
  const term = search.value.trim().toLocaleLowerCase('ru')
  return (result.value?.rows || []).filter(
    (row) =>
      !term ||
      `${row.name} ${row.branch_id} ${row.region_name || ''}`
        .toLocaleLowerCase('ru')
        .includes(term),
  )
})

const selectedNames = computed(() =>
  resources.value
    .filter((r) => selected.value.includes(r.resource_id))
    .map((r) => r.name)
    .join(', '),
)

const modes = [
  { id: 'quantity', title: 'Расход' },
  { id: 'per_m2', title: 'На м²' },
  { id: 'per_visitor', title: 'На посетителя' },
]

const hasPriorityData = computed(() =>
  rows.value.some((row) => row.priority_rub !== null),
)

const chartTabs = computed(() => {
  const tabs = []
  if (hasPriorityData.value) {
    tabs.push({ id: 'priority', label: 'Перерасход (₽)' })
  }
  const candidateResources = selected.value.length
    ? resources.value.filter((r) => selected.value.includes(r.resource_id))
    : resources.value
  for (const r of candidateResources) {
    if (rows.value.some((row) => value(metric(row, r)) !== null)) {
      tabs.push({ id: r.resource_id, label: r.name })
    }
  }
  return tabs
})

const effectiveChartTab = computed({
  get() {
    if (chartTabs.value.some((t) => t.id === chartFocus.value)) {
      return chartFocus.value
    }
    return chartTabs.value[0]?.id || ''
  },
  set(val) {
    chartFocus.value = val
  },
})

const activeChartResource = computed(() =>
  resources.value.find((r) => r.resource_id === effectiveChartTab.value),
)

const chartIsMoney = computed(() => effectiveChartTab.value === 'priority')

const chartTitle = computed(() => {
  if (chartIsMoney.value) return 'Топ отделений по оценке перерасхода'
  if (activeChartResource.value) {
    return `${activeChartResource.value.name} · сравнение отделений`
  }
  return 'Сравнение отделений'
})

const chartItems = computed(() => {
  if (chartIsMoney.value) {
    return rows.value
      .filter((row) => row.priority_rub !== null)
      .map((row) => ({
        id: row.branch_id,
        label: row.name,
        hint: row.rank ? `#${row.rank}` : '',
        value: row.priority_rub,
        tone: Number(row.priority_rub) > 0 ? 'danger' : 'primary',
        resourceId: selected.value[0] || resources.value[0]?.resource_id || 'water',
      }))
  }
  const res = activeChartResource.value
  if (!res) return []
  return rows.value
    .map((row) => {
      const m = metric(row, res)
      const val = value(m)
      return {
        id: row.branch_id,
        label: row.name,
        hint: row.area_m2 ? `${number(row.area_m2, 2)} м²` : '',
        value: val,
        tone: 'primary',
        resourceId: res.resource_id,
      }
    })
    .filter((i) => i.value !== null)
})

const chartUnit = computed(() => {
  if (chartIsMoney.value) return ''
  return activeChartResource.value ? unit(activeChartResource.value) : ''
})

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
        resources: selected.value,
        mode: mode.value,
        search: search.value,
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
  const query = new URLSearchParams({
    period: period.value,
    resources: selected.value.join(','),
  })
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

watch([period, region, () => selected.value.join(',')], () => {
  persist()
  drawerOpen.value = false
  load()
})
watch([mode, search], persist)
onMounted(load)

function toggleResource(resourceId) {
  if (selected.value.includes(resourceId)) {
    selected.value = selected.value.filter((id) => id !== resourceId)
  } else {
    selected.value = [...selected.value, resourceId]
  }
}

function metric(row, resource) {
  return row.metrics.find((item) => item.resource_id === resource.resource_id)
}
function value(item) {
  if (!item) return null
  return mode.value === 'per_m2'
    ? item.quantity_per_m2
    : mode.value === 'per_visitor'
      ? item.quantity_per_visitor
      : item.quantity
}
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
  return `${resource.unit_label || resource.unit}${mode.value === 'per_m2' ? '/м²' : mode.value === 'per_visitor' ? '/пос.' : ''}`
}

function formatMetric(item) {
  const raw = value(item)
  if (raw === null || raw === undefined) return ''
  return number(raw)
}

function openDetail(branchId, resourceId) {
  detailBranch.value = branchId
  detailResource.value = resourceId || selected.value[0] || resources.value[0]?.resource_id || 'water'
  drawerOpen.value = true
}

function openDetailFromChart(item) {
  openDetail(item.id, item.resourceId)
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
        <h2>Сравнение отделений</h2>
        <p class="muted">Отбирайте ресурсы для рейтинга и нажимайте на показатель или строку для разбора причин.</p>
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
      <label>
        Месяц
        <input type="month" v-model="period" aria-label="Месяц аналитики" />
      </label>
      <label>
        Регион
        <Select
          v-model="regionSelect"
          :options="regionSelectOptions"
          optionLabel="name"
          optionValue="id"
          aria-label="Регион аналитики"
        />
      </label>
      <label class="branch-search">
        Найти отделение
        <InputText
          type="search"
          v-model="search"
          placeholder="Название или код"
          aria-label="Найти отделение"
        />
      </label>
    </div>

    <div class="resource-chip-bar" role="group" aria-label="Ресурсы в рейтинге">
      <span class="chip-bar-label">Ресурсы в рейтинге:</span>
      <button
        v-for="r in resources"
        :key="r.resource_id"
        type="button"
        class="resource-chip"
        :aria-pressed="selected.includes(r.resource_id)"
        @click="toggleResource(r.resource_id)"
      >
        <span class="chip-dot" aria-hidden="true" />
        <span>{{ r.name }}</span>
        <small>{{ unit(r) }}</small>
      </button>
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
        <strong>{{ result.summary.branches }}</strong>
      </div>
      <div class="kpi-card">
        <small>Участвуют в рейтинге</small>
        <strong>{{ result.summary.ranked }} <span class="kpi-sub">из {{ result.summary.branches }}</span></strong>
      </div>
      <div class="kpi-card" :class="{ 'kpi-warning': result.summary.priority_rub && Number(result.summary.priority_rub) > 0 }">
        <small>Перерасход · {{ result.period }}</small>
        <strong>{{
          result.summary.priority_rub === null
            ? 'Нет полной оценки'
            : money(result.summary.priority_rub)
        }}</strong>
      </div>
    </div>

    <section v-if="chartItems.length" class="panel chart-panel">
      <RankingBarChart
        :items="chartItems"
        :value-kind="chartIsMoney ? 'money' : 'quantity'"
        :unit="chartUnit"
        :active-id="drawerOpen ? detailBranch : ''"
        :title="chartTitle"
        subtitle="Нажмите на строку, чтобы открыть разбор отделения"
        @select="openDetailFromChart"
      >
        <template v-if="chartTabs.length > 1" #controls>
          <div class="chart-pills" role="group" aria-label="Показатель диаграммы">
            <button
              v-for="tab in chartTabs"
              :key="tab.id"
              type="button"
              class="resource-chip compact"
              :aria-pressed="effectiveChartTab === tab.id"
              @click="effectiveChartTab = tab.id"
            >
              {{ tab.label }}
            </button>
          </div>
        </template>
      </RankingBarChart>
    </section>

    <section class="panel ranking-panel" :aria-busy="loading">
      <div class="ranking-intro">
        <p v-if="selected.length"><b>В рейтинге:</b> {{ selectedNames }}.</p>
        <p v-else class="notice" role="status">
          Выберите хотя бы один ресурс выше, чтобы рассчитать рейтинг перерасхода.
        </p>
        <small>
          Оценка показывает стоимость превышения ориентиров за месяц. Неполные оценки остаются в таблице со статусом.
        </small>
      </div>

      <div class="table-wrap">
        <table class="resource-table" aria-label="Рейтинг отделений по выбранным ресурсам">
          <thead>
            <tr>
              <th scope="col" class="rank-col">Место</th>
              <th scope="col" class="branch-column">Отделение</th>
              <th
                v-for="resource in resources"
                :key="resource.resource_id"
                scope="col"
                :class="{ 'col-active': selected.includes(resource.resource_id) }"
              >
                <div class="th-resource">
                  <span>{{ resource.name }}</span>
                  <small>{{ unit(resource) }}</small>
                </div>
              </th>
              <th scope="col" class="priority-column">
                Перерасход<small>₽ за месяц</small>
              </th>
              <th scope="col" class="action-col">Разбор</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="row in rows"
              :key="row.branch_id"
              :class="{
                'row-expanded': drawerOpen && detailBranch === row.branch_id,
                'row-unranked': row.rank === null,
              }"
            >
              <td class="rank-col">
                <span
                  v-if="row.rank !== null"
                  class="rank-number"
                  :class="{ 'first-rank': row.rank === 1 }"
                >
                  {{ row.rank }}
                </span>
                <span v-else class="muted">—</span>
              </td>
              <th scope="row" class="branch-column">
                <span class="branch-name">{{ row.name }}</span>
                <small class="branch-meta">
                  {{ row.branch_id }} · {{ row.region_name || `Регион ${row.region_id}` }} · {{ number(row.area_m2) }} м²
                </small>
                <small class="attendance-context">
                  {{ attendanceTitle(row.attendance) }}<template v-if="row.attendance?.context"> · {{ row.attendance.context }}</template>
                </small>
              </th>
              <td
                v-for="resource in resources"
                :key="resource.resource_id"
                :class="{ 'resource-selected': selected.includes(resource.resource_id) }"
              >
                <button
                  v-if="value(metric(row, resource)) !== null"
                  type="button"
                  class="quantity-button"
                  :disabled="loading"
                  :aria-label="`${row.name}: открыть расчёт — ${resource.name}`"
                  @click="openDetail(row.branch_id, resource.resource_id)"
                >
                  {{ formatMetric(metric(row, resource)) }}
                </button>
                <span v-else class="missing-value">{{ missing(metric(row, resource)) }}</span>
                <small v-if="value(metric(row, resource)) !== null">{{ unit(resource) }}</small>
              </td>
              <td class="priority-column">
                <strong v-if="row.priority_rub !== null" class="priority-money">
                  {{ money(row.priority_rub) }}
                </strong>
                <template v-else>
                  <Tag
                    :value="row.rank_status === 'no_selection' ? 'Ресурсы не выбраны' : 'Вне рейтинга'"
                    severity="warn"
                  />
                  <details v-if="row.rank_reasons.length" class="rank-reasons">
                    <summary>Причина</summary>
                    <ul>
                      <li v-for="reason in row.rank_reasons" :key="reason">{{ reason }}</li>
                    </ul>
                  </details>
                </template>
              </td>
              <td class="action-col">
                <button
                  type="button"
                  class="quiet-button"
                  @click="openDetail(row.branch_id, selected[0] || resources[0]?.resource_id)"
                >
                  Разбор
                  <AppIcon name="arrowRight" :size="14" />
                </button>
              </td>
            </tr>
            <tr v-if="!rows.length">
              <td :colspan="resources.length + 4" class="empty-state">
                <b>{{ search ? 'Отделения не найдены' : 'Нет доступных отделений' }}</b>
                <p>
                  {{
                    search
                      ? 'Попробуйте другое название или код ОПС.'
                      : 'Выберите другой регион или проверьте права доступа.'
                  }}
                </p>
                <Button v-if="search" type="button" label="Очистить поиск" severity="secondary" @click="search = ''" />
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <small class="table-footer">
        Показано {{ rows.length }} из {{ result.rows.length }}. Нажмите на число расхода или кнопку «Разбор», чтобы увидеть ориентиры и запросить проверку.
      </small>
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
