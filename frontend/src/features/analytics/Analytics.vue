<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { api, money, number, resourceTitle } from '../../api'
import BranchAnalytics from './BranchAnalytics.vue'

const props = defineProps(['branches', 'role', 'catalog', 'scopeId'])
const emit = defineEmits(['open', 'works', 'context'])
const storageKey = `energy.analytics.${props.scopeId || props.role}`
let saved = {}
try {
  const parsed = JSON.parse(sessionStorage.getItem(storageKey) || '{}')
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed))
    saved = parsed
} catch {
  /* Filters are optional. */
}
const catalogResources = props.catalog?.resources || []
const validIDs = new Set(
  catalogResources.map((resource) => resource.resource_id)
)
const period = ref(saved.period || '2026-10')
const region = ref(saved.region || '')
const selected = ref(
  Array.isArray(saved.resources)
    ? saved.resources.filter((id) => validIDs.has(id))
    : validIDs.has('water')
      ? ['water']
      : catalogResources.slice(0, 1).map((r) => r.resource_id)
)
const mode = ref(
  ['quantity', 'per_m2', 'per_visitor'].includes(saved.mode)
    ? saved.mode
    : 'quantity'
)
const search = ref(saved.search || '')
const result = ref(null),
  loading = ref(false),
  error = ref(''),
  updated = ref('')
const expanded = ref(''),
  detailResource = ref('water')
let requestVersion = 0
watch([expanded,detailResource,selected,period], () => emit('context', {branch_id:expanded.value,resource_id:expanded.value?detailResource.value:(selected.value.length===1?selected.value[0]:''),period:period.value}), {immediate:true,deep:true})
const order = ['water', 'EL', 'HEAT', 'GAS']
const resources = computed(() =>
  [...(result.value?.resources || catalogResources)].sort((a, b) => {
    const left = order.indexOf(a.resource_id),
      right = order.indexOf(b.resource_id)
    return (
      (left < 0 ? 99 : left) - (right < 0 ? 99 : right) ||
      a.name.localeCompare(b.name, 'ru')
    )
  })
)
const regionOptions = computed(
  () =>
    result.value?.regions || [
      ...new Map(
        (props.branches || []).map((b) => [
          b.region_id,
          {
            id: b.region_id,
            name: b.region_name || `Регион ${b.region_id}`,
          },
        ])
      ).values(),
    ]
)
const rows = computed(() => {
  const term = search.value.trim().toLocaleLowerCase('ru')
  return (result.value?.rows || []).filter(
    (row) =>
      !term ||
      `${row.name} ${row.branch_id} ${row.region_name || ''}`
        .toLocaleLowerCase('ru')
        .includes(term)
  )
})
const selectedNames = computed(() =>
  resources.value
    .filter((r) => selected.value.includes(r.resource_id))
    .map((r) => r.name)
    .join(', ')
)
const modes = [
  { id: 'quantity', title: 'Расход' },
  { id: 'per_m2', title: 'На м²' },
  { id: 'per_visitor', title: 'На посетителя' },
]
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
      })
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
  expanded.value = ''
  load()
})
watch([mode, search], persist)
onMounted(load)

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
  if (item.assessment_status === 'no_meter') return 'Нет прибора учёта'
  if (item.quantity === null) return 'Нет полного расхода'
  if (mode.value === 'per_visitor')
    return item.per_visitor_status === 'zero_visitors'
      ? 'Посещаемость равна нулю'
      : 'Нет посещаемости'
  if (mode.value === 'per_m2') return 'Нет площади'
  return 'Нет данных'
}
function unit(resource) {
  return `${resource.unit_label || resource.unit}${mode.value === 'per_m2' ? '/м²' : mode.value === 'per_visitor' ? '/посетителя' : ''}`
}
function openDetail(row, resource) {
  if (
    expanded.value === row.branch_id &&
    detailResource.value === resource.resource_id
  ) {
    expanded.value = ''
    return
  }
  detailResource.value = resource.resource_id
  expanded.value = row.branch_id
}
function signed(value) {
  return value === null
    ? 'Нет данных'
    : `${Number(value) > 0 ? '+' : ''}${number(value)}`
}
</script>

<template>
  <section class="panel overview-controls" aria-label="Настройки аналитики">
    <div class="fields toolbar">
      <div>
        <h2>Отделения и расход ресурсов</h2>
        <p class="muted">Сравнивай нагрузку и выбирай ресурсы для рейтинга.</p>
      </div>
      <button type="button" class="refresh" @click="load" :disabled="loading">
        {{ loading ? 'Обновляю…' : 'Обновить' }}
      </button>
    </div>
    <div class="overview-filters">
      <label
        >Месяц<input type="month" v-model="period" aria-label="Месяц аналитики"
      /></label>
      <label
        >Регион<select v-model="region" aria-label="Регион аналитики">
          <option value="">Все доступные регионы</option>
          <option
            v-for="option in regionOptions"
            :key="option.id"
            :value="option.id"
          >
            {{ option.name }}
          </option>
        </select></label
      >
      <label class="branch-search"
        >Найти отделение<input
          type="search"
          v-model="search"
          placeholder="Название или код ОПС"
          aria-label="Найти отделение"
      /></label>
    </div>
    <div class="mode-line">
      <div class="metric-modes" role="group" aria-label="Показатель расхода">
        <button
          v-for="option in modes"
          :key="option.id"
          type="button"
          :aria-pressed="mode === option.id"
          @click="mode = option.id"
        >
          {{ option.title }}
        </button>
      </div>
      <span class="muted" role="status" aria-live="polite">{{
        loading
          ? 'Загружаю показатели…'
          : updated
            ? `Обновлено в ${updated}`
            : ''
      }}</span>
    </div>
  </section>

  <div v-if="error" class="panel" role="alert">
    <p>{{ error }}</p>
    <button type="button" class="refresh" @click="load">
      Повторить загрузку
    </button>
  </div>
  <template v-if="result">
    <div class="overview-summary" :aria-busy="loading">
      <div>
        <small>Отделений в выборке</small
        ><strong>{{ result.summary.branches }}</strong>
      </div>
      <div>
        <small>В рейтинге</small
        ><strong
          >{{ result.summary.ranked }}
          <span>из {{ result.summary.branches }}</span></strong
        >
      </div>
      <div>
        <small>Оценка перерасхода · {{ result.period }}</small
        ><strong>{{
          result.summary.priority_rub === null
            ? 'Нет полной оценки'
            : money(result.summary.priority_rub)
        }}</strong>
      </div>
    </div>
    <section class="panel ranking-panel" :aria-busy="loading">
      <div class="ranking-intro">
        <p v-if="selected.length"><b>В рейтинге:</b> {{ selectedNames }}.</p>
        <p v-else role="status">
          Выбери хотя бы один ресурс чекбоксом в заголовке таблицы, чтобы
          построить рейтинг.
        </p>
        <small
          >Оценка — стоимость превышения ориентиров за месяц. Неполные оценки
          исключены из рейтинга; строки остаются в таблице.</small
        >
      </div>
      <div class="resource-table-wrap">
        <small class="scroll-hint">Таблицу можно прокрутить вправо →</small>
        <table
          class="resource-table"
          aria-label="Рейтинг отделений по выбранным ресурсам"
        >
          <thead>
            <tr>
              <th scope="col" class="branch-column">Отделение</th>
              <th
                v-for="resource in resources"
                :key="resource.resource_id"
                scope="col"
              >
                <label class="resource-choice"
                  ><input
                    type="checkbox"
                    :value="resource.resource_id"
                    v-model="selected"
                    :aria-label="`Учитывать ${resource.name} в рейтинге`"
                  /><span
                    >{{ resource.name
                    }}<small>{{ unit(resource) }}</small></span
                  ></label
                >
              </th>
              <th scope="col">Место<small>в выборке</small></th>
              <th scope="col" class="priority-column">
                Оценка перерасхода<small>₽ за месяц</small>
              </th>
            </tr>
          </thead>
          <tbody>
            <template v-for="row in rows" :key="row.branch_id">
              <tr
                :class="{
                  'row-expanded': expanded === row.branch_id,
                  'row-unranked': row.rank === null,
                }"
              >
                <th scope="row" class="branch-column">
                  <span class="branch-name">{{ row.name }}</span>
                  <small
                    >{{ row.branch_id }} ·
                    {{ row.region_name || `Регион ${row.region_id}` }}</small
                  >
                  <small
                    >{{ number(row.area_m2) }} м² ·
                    {{ attendanceTitle(row.attendance) }}</small
                  >
                  <small
                    v-if="row.attendance?.context"
                    class="attendance-context"
                    >{{ row.attendance.context }}</small
                  >
                </th>
                <td
                  v-for="resource in resources"
                  :key="resource.resource_id"
                  :class="{
                    'resource-selected': selected.includes(
                      resource.resource_id
                    ),
                  }"
                >
                  <button
                    v-if="value(metric(row, resource)) !== null"
                    type="button"
                    class="quantity-button"
                    :disabled="loading"
                    :aria-expanded="
                      expanded === row.branch_id &&
                      detailResource === resource.resource_id
                    "
                    :aria-label="`${row.name}: открыть расчёт — ${resource.name}`"
                    @click="openDetail(row, resource)"
                  >
                    {{ number(value(metric(row, resource))) }}
                  </button>
                  <span v-else class="missing-value">{{
                    missing(metric(row, resource))
                  }}</span>
                  <small v-if="value(metric(row, resource)) !== null">{{
                    unit(resource)
                  }}</small>
                </td>
                <td>
                  <span
                    v-if="row.rank !== null"
                    class="rank-number"
                    :class="{ 'first-rank': row.rank === 1 }"
                    >{{ row.rank }}</span
                  ><span v-else class="muted">—</span>
                </td>
                <td class="priority-column">
                  <strong v-if="row.priority_rub !== null">{{
                    money(row.priority_rub)
                  }}</strong>
                  <template v-else
                    ><span class="unranked-badge">{{
                      row.rank_status === 'no_selection'
                        ? 'Ресурсы не выбраны'
                        : 'Вне рейтинга'
                    }}</span>
                    <details
                      v-if="row.rank_reasons.length"
                      class="rank-reasons"
                    >
                      <summary>Почему?</summary>
                      <ul>
                        <li v-for="reason in row.rank_reasons" :key="reason">
                          {{ reason }}
                        </li>
                      </ul>
                    </details></template
                  >
                </td>
              </tr>
              <tr v-if="expanded === row.branch_id" class="detail-row">
                <td :colspan="resources.length + 3">
                  <div class="detail-content">
                    <div class="detail-heading">
                      <div>
                        <small>{{ row.name }}</small>
                        <h3>
                          {{ resourceTitle(detailResource) }} ·
                          {{ result.period }}
                        </h3>
                      </div>
                      <div class="detail-actions">
                        <button
                          type="button"
                          class="refresh"
                          @click="emit('open', row.branch_id)"
                        >
                          Открыть учёт</button
                        ><button
                          type="button"
                          class="refresh"
                          @click="expanded = ''"
                        >
                          Закрыть подробности
                        </button>
                      </div>
                    </div>
                    <BranchAnalytics
                      :key="`${row.branch_id}:${detailResource}:${result.period}`"
                      :branch="row.branch_id"
                      :role="role"
                      :initial-period="result.period"
                      :resource-id="detailResource"
                      @works="(id) => emit('works', id)"
                    />
                  </div>
                </td>
              </tr>
            </template>
            <tr v-if="!rows.length">
              <td :colspan="resources.length + 3" class="empty-state">
                <b>{{
                  search ? 'Отделения не найдены' : 'Нет доступных отделений'
                }}</b>
                <p>
                  {{
                    search
                      ? 'Попробуй другое название или код.'
                      : 'Выбери другой регион или проверь доступ.'
                  }}
                </p>
                <button
                  v-if="search"
                  type="button"
                  class="refresh"
                  @click="search = ''"
                >
                  Очистить поиск
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <small class="table-footer"
        >Показано {{ rows.length }} из {{ result.rows.length }}. Нажми на
        значение расхода, чтобы увидеть основание и запросить проверку.</small
      >
    </section>

    <section class="weather-section" aria-label="Погодный контекст">
      <div class="weather-title">
        <h2>Погодный контекст · {{ result.period }}</h2>
        <small
          >Справочная информация: погода и посещаемость пока не изменяют
          детектор и рейтинг.</small
        >
      </div>
      <div v-if="result.weather.length" class="weather-grid">
        <article
          v-for="weather in result.weather"
          :key="weather.region_id"
          class="panel weather-card"
        >
          <small>{{
            result.regions.find((r) => r.id === weather.region_id)?.name ||
            `Регион ${weather.region_id}`
          }}</small>
          <div class="weather-main">
            <strong>{{
              weather.mean_temperature_c === null
                ? 'Нет данных'
                : `${number(weather.mean_temperature_c)} °C`
            }}</strong
            ><span>средняя за месяц</span>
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
          <small>{{ weather.station_proxy }}</small
          ><span
            v-if="weather.source.startsWith('synthetic')"
            class="synthetic-badge"
            >Синтетические данные</span
          >
        </article>
      </div>
      <div v-else class="panel muted">
        За этот месяц погодных данных для выбранных регионов нет.
      </div>
    </section>
  </template>
  <div v-else-if="loading" class="panel" role="status">
    Загружаю сводку отделений…
  </div>
</template>

<style scoped src="./analytics.css"></style>
