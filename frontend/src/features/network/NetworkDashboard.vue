<script setup>
import { computed, onActivated, ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import BranchAnalytics from '../analytics/BranchAnalytics.vue'
import { api, money, number, resourceTitle } from '../../api'
import NetworkMap from './NetworkMap.vue'
import { indexTone, kinds } from './networkMetrics'

const props = defineProps({ account: Object, branch: Object, catalog: Object })
const emit = defineEmits(['open-branch', 'metering', 'works'])
const objectDashboard = computed(() => props.account.role === 'branch_manager')
const lockedRegion = props.account.region_id || ''
const lockedCity = props.account.city_id || ''
const region = ref(lockedRegion)
const city = ref(lockedCity)
const kind = ref('')
const period = ref('2026-10')
const resource = ref('EL')
const sort = ref('index-desc')
const report = ref(null)
const works = ref([])
const error = ref('')
const loading = ref(true)
const refresh = ref(0)
const inspection = ref(null)
const inspectionOpen = ref(false)
const resources = computed(() => props.catalog?.resources || [])
const unit = computed(() => resources.value.find((item) => item.resource_id === resource.value)?.unit_label || report.value?.unit || '')
const regionName = computed(() => report.value?.regions.find((area) => area.id === region.value)?.name || props.branch?.region_name || '')
const cityName = computed(() => report.value?.cities.find((area) => area.id === city.value)?.name || '')
const tableTitle = computed(() => ({ region: 'Рейтинг регионов', city: 'Рейтинг населённых пунктов', object: 'Рейтинг объектов' })[report.value?.level])
const workLabels = { requested: 'Ожидает назначения', assigned: 'Назначена', in_progress: 'В работе', completed: 'Завершена', cancelled: 'Отменена' }

const orderings = {
  'index-desc': ['index', -1],
  'index-asc': ['index', 1],
  quantity: ['quantity', -1],
  cost_rub: ['cost_rub', -1],
  quantity_per_m2: ['quantity_per_m2', -1],
}
const sorted = computed(() => {
  const [field, direction] = orderings[sort.value]
  return [...(report.value?.rows || [])].sort((a, b) => {
    if (a[field] == null || b[field] == null) {
      return (a[field] == null) - (b[field] == null) || a.name.localeCompare(b.name, 'ru')
    }
    return (Number(a[field]) - Number(b[field])) * direction || a.name.localeCompare(b.name, 'ru')
  })
})
const problems = computed(() => [...(report.value?.problems || [])]
  .sort((a, b) => Number(b.index) - Number(a.index)).slice(0, 6))

onActivated(() => {
  if (report.value) refresh.value++
})
watch([period, resource, region, city, kind, refresh], async (_, __, onCleanup) => {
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
  loading.value = true
  error.value = ''
  try {
    const [next, nextWorks] = await Promise.all([
      api(`/analytics/network?${query}`, { signal: request.signal }),
      objectDashboard.value ? api('/works', { signal: request.signal }).catch(() => []) : [],
    ])
    if (request.signal.aborted) return
    report.value = next
    works.value = nextWorks.filter((work) => work.branch_id === props.branch?.branch_id)
  } catch (e) {
    if (!request.signal.aborted) error.value = e.message
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate: true })

function chooseRegion(id) {
  region.value = id
  city.value = lockedCity
}
function select(row) {
  if (row.branch_id) emit('open-branch', row.branch_id)
  else if (report.value.level === 'region') chooseRegion(row.region_id)
  else city.value = row.city_id
}
function inspect(row) {
  inspection.value = { branch: row.branch_id, period: period.value }
  inspectionOpen.value = true
}
function openWorks(id) {
  inspectionOpen.value = false
  emit('works', id)
}
function amount(value, suffix) {
  return value == null ? '—' : `${number(value)} ${suffix}`
}
</script>

<template>
  <section class="network-dashboard" aria-label="Обзор сети">
    <div class="network-toolbar panel">
      <nav v-if="!objectDashboard" class="territory-path" aria-label="Текущая территория">
        <button v-if="!lockedRegion && region" type="button" @click="chooseRegion('')">Россия</button>
        <span v-else-if="!lockedRegion">Россия</span>
        <template v-if="regionName && region">
          <span v-if="!lockedRegion" aria-hidden="true">›</span>
          <button v-if="city && !lockedCity" type="button" @click="city = ''">{{ regionName }}</button>
          <span v-else>{{ regionName }}</span>
        </template>
        <template v-if="cityName && city"><span aria-hidden="true">›</span><span>{{ cityName }}</span></template>
      </nav>
      <div v-else class="territory-path"><strong>{{ branch?.name || 'Объект' }}</strong></div>
      <div class="network-filters">
        <label v-if="!objectDashboard && !lockedRegion">Регион
          <select aria-label="Регион" :value="region" @change="chooseRegion($event.target.value)">
            <option value="">Все доступные регионы</option>
            <option v-for="area in report?.regions || []" :key="area.id" :value="area.id">{{ area.name }}</option>
          </select>
        </label>
        <label v-if="!objectDashboard && region && !lockedCity">Населённый пункт
          <select v-model="city" aria-label="Населённый пункт">
            <option value="">Все населённые пункты</option>
            <option v-for="area in report?.cities || []" :key="area.id" :value="area.id">{{ area.name }}</option>
          </select>
        </label>
        <label v-if="!objectDashboard">Тип объекта
          <select v-model="kind" aria-label="Тип объекта">
            <option value="">Все типы</option>
            <option v-for="(title, id) in kinds" :key="id" :value="id">{{ title }}</option>
          </select>
        </label>
        <label>Месяц <input v-model="period" type="month" required /></label>
        <label>Ресурс
          <select v-model="resource" aria-label="Ресурс">
            <option v-for="item in resources" :key="item.resource_id" :value="item.resource_id">{{ resourceTitle(item.resource_id) }}</option>
          </select>
        </label>
      </div>
    </div>

    <p v-if="error" class="notice notice-error" role="alert">{{ error }} <button type="button" @click="refresh++">Повторить</button></p>
    <p v-else-if="loading" class="network-state panel" role="status">Загружаем данные за выбранный месяц…</p>
    <p v-else-if="!report?.summary.object_count" class="network-state panel">По этим фильтрам нет доступных объектов.</p>
    <template v-else>
      <dl class="network-summary">
        <div class="panel"><dt>Расход</dt><dd>{{ amount(report.summary.quantity, unit) }}</dd><small>Данные по {{ report.summary.quantity_count }} из {{ report.summary.object_count }}</small></div>
        <div class="panel"><dt>Затраты</dt><dd>{{ report.summary.cost_rub == null ? '—' : money(report.summary.cost_rub) }}</dd><small>Данные по {{ report.summary.cost_count }} из {{ report.summary.object_count }}</small></div>
        <div class="panel"><dt>Индекс по электричеству</dt><dd :class="indexTone(report.summary.index)">{{ number(report.summary.index) }}</dd><small>Оценено {{ report.summary.assessed_count }} из {{ report.summary.object_count }}</small></div>
        <div class="panel"><dt>Факт и ориентир</dt><dd>{{ number(report.summary.actual_kwh) }} / {{ amount(report.summary.expected_kwh, 'кВт·ч') }}</dd><small>{{ report.summary.anomaly_count }} с индексом выше 120</small></div>
      </dl>

      <template v-if="objectDashboard">
        <div class="network-object panel">
          <div class="network-actions" v-if="branch">
            <Button label="Открыть карточку" outlined @click="emit('open-branch', branch.branch_id)" />
            <Button v-if="account.can_record" label="Внести показание" @click="emit('metering', branch.branch_id, resource, period)" />
            <Button label="Открыть работы" outlined @click="openWorks(branch.branch_id)" />
          </div>
          <h2>Работы по объекту</h2>
          <ul v-if="works.length" class="network-works">
            <li v-for="work in works.slice(0, 6)" :key="work.work_id"><span>{{ work.title || 'Проверка потребления' }}</span><strong>{{ workLabels[work.status] || work.status }}</strong></li>
          </ul>
          <p v-else class="muted">Заявок по объекту пока нет.</p>
          <p v-if="report.rows.some((row) => row.data_source?.startsWith('synthetic_'))" class="network-data-note">Демонстрационные данные объекта.</p>
        </div>
      </template>

      <template v-else>
        <div class="network-body">
          <article class="network-map-panel panel">
            <h2>Карта объектов</h2>
            <NetworkMap :level="report.level" :region="region" :rows="report.rows" @select="select" />
            <p class="network-data-note">Демонстрационные данные. Координаты объектов условные. Границы Natural Earth.</p>
          </article>
          <aside class="network-problems panel">
            <h2>Объекты с превышением</h2>
            <p v-if="!problems.length" class="muted">В этом срезе нет объектов с индексом выше 120.</p>
            <ul v-else>
              <li v-for="item in problems" :key="item.id">
                <button type="button" class="network-link" @click="select(item)">{{ item.name }}</button>
                <strong class="excess">{{ number(item.index) }}</strong>
                <small>{{ amount(item.actual_kwh, 'кВт·ч') }} при ориентире {{ amount(item.expected_kwh, 'кВт·ч') }}<span v-if="item.excess_cost_rub" title="Оценка по средней цене кВт·ч за выбранный месяц"> · {{ money(item.excess_cost_rub) }} превышения</span></small>
                <button v-if="account.can_request" type="button" class="network-link network-investigate" @click="inspect(item)">Разобрать отклонение</button>
              </li>
            </ul>
          </aside>
        </div>

        <article class="network-ranking panel">
          <div class="network-ranking-heading">
            <h2>{{ tableTitle }}</h2>
            <label>Сортировка
              <select v-model="sort">
                <option value="index-desc">Высокий индекс</option>
                <option value="index-asc">Низкий индекс</option>
                <option value="quantity">Расход</option>
                <option value="cost_rub">Затраты</option>
                <option value="quantity_per_m2">Расход на м²</option>
              </select>
            </label>
          </div>
          <div class="network-table-scroll" tabindex="0" aria-label="Таблица рейтинга">
            <table>
              <thead><tr><th scope="col">Название</th><th scope="col">Индекс</th><th scope="col">Расход</th><th scope="col">Затраты</th><th scope="col">На м²</th><th scope="col">Оценено</th><th scope="col">К прошлому месяцу</th></tr></thead>
              <tbody>
                <tr v-for="row in sorted" :key="row.id">
                  <th scope="row"><button type="button" class="network-link" @click="select(row)">{{ row.name }}</button><small v-if="row.kind">{{ kinds[row.kind] || row.kind }}</small></th>
                  <td :class="indexTone(row.index)">{{ number(row.index) }}<small v-if="row.anomaly_count">{{ row.anomaly_count }} с превышением</small></td>
                  <td>{{ amount(row.quantity, unit) }}<small v-if="row.quantity_count !== row.object_count">{{ row.quantity_count }} из {{ row.object_count }}</small></td>
                  <td>{{ row.cost_rub == null ? '—' : money(row.cost_rub) }}<small v-if="row.cost_count !== row.object_count">{{ row.cost_count }} из {{ row.object_count }}</small></td>
                  <td>{{ amount(row.quantity_per_m2, unit) }}</td>
                  <td>{{ row.assessed_count }} из {{ row.object_count }}</td>
                  <td>{{ amount(row.index_change, 'п.') }}<small v-if="row.comparable_count">{{ row.comparable_count }} сопоставлено</small></td>
                </tr>
              </tbody>
            </table>
          </div>
          <p class="network-data-note">100 соответствует демо-ориентиру по типу, площади и сезону. Меньший индекс означает меньший расход относительно ориентира.</p>
        </article>
      </template>
    </template>

    <Dialog v-model:visible="inspectionOpen" modal header="Отклонение по электричеству" :style="{ width: 'min(720px, 96vw)' }" @hide="inspection = null">
      <BranchAnalytics v-if="inspection" :branch="inspection.branch" :initial-period="inspection.period" resource-id="EL" :role="account.role" @works="openWorks(inspection.branch)" />
    </Dialog>
  </section>
</template>

<style scoped>
.network-dashboard { display: grid; gap: 16px; min-width: 0; }
.network-dashboard .panel { margin: 0; }
.network-toolbar, .network-map-panel, .network-problems, .network-ranking, .network-object, .network-state { padding: 16px 18px; min-width: 0; }
.territory-path { display: flex; flex-wrap: wrap; gap: 6px 10px; align-items: center; min-height: 22px; margin-bottom: 12px; font-weight: 650; }
.network-filters, .network-actions { display: flex; gap: 10px 12px; align-items: end; flex-wrap: wrap; }
.network-filters label, .network-ranking-heading label { display: grid; gap: 4px; color: var(--muted); font-size: 12px; }
.network-dashboard select, .network-dashboard input { font: inherit; font-size: 14px; min-height: 36px; padding: 6px 10px; border: 1px solid var(--stroke); border-radius: 8px; background: var(--surface); color: var(--ink); }
.network-summary { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin: 0; }
.network-summary > div { padding: 14px 16px; }
.network-summary dt, .network-summary small, .network-data-note { color: var(--muted); font-size: 12px; }
.network-summary dd { margin: 4px 0; font-size: clamp(15px, 1.6vw, 23px); font-weight: 680; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.network-body { display: grid; grid-template-columns: minmax(0, 3fr) minmax(205px, 1fr); gap: 16px; }
.network-dashboard h2 { margin: 0 0 10px; font-size: 17px; }
.network-data-note { margin: 9px 0 0; }
.network-problems ul, .network-works { list-style: none; margin: 0; padding: 0; }
.network-problems li { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 4px 8px; padding: 9px 0; border-bottom: 1px solid var(--stroke); }
.network-problems li:last-child { border-bottom: 0; }
.network-problems small, .network-investigate { grid-column: 1 / -1; color: var(--muted); }
.network-link, .territory-path button { padding: 0; border: none; background: none; text-align: left; color: var(--accent); cursor: pointer; font: inherit; font-weight: 650; }
.network-link:hover, .territory-path button:hover { text-decoration: underline; }
.network-investigate { font-size: 12px; justify-self: start; }
.network-ranking-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 12px; }
.network-ranking-heading h2 { margin-bottom: 0; }
.network-table-scroll { max-width: 100%; overflow-x: auto; }
.network-ranking table { border-collapse: collapse; width: 100%; min-width: 630px; font-size: 13px; font-variant-numeric: tabular-nums; }
.network-ranking th, .network-ranking td { padding: 8px 10px; text-align: left; border-bottom: 1px solid var(--stroke); }
.network-ranking thead { background: var(--surface-soft); }
.network-ranking tbody tr:hover { background: var(--surface-soft); }
.network-ranking small { display: block; margin-top: 2px; color: var(--muted); font-weight: 400; }
.network-object h2 { margin: 14px 0 8px; }
.network-works li { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 4px 14px; padding: 9px 0; border-bottom: 1px solid var(--stroke); }
.network-dashboard .efficient { color: #1c6c54; }
.network-dashboard .elevated { color: #825907; }
.network-dashboard .excess { color: #a22e2a; }
.network-dashboard .missing { color: var(--muted); }
@media (max-width: 900px) { .network-body { grid-template-columns: 1fr; } }
@media (max-width: 650px) { .network-summary { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
