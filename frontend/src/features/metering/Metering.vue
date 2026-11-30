<script setup>
import { computed, defineAsyncComponent, nextTick, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Tab from 'primevue/tab'
import TabList from 'primevue/tablist'
import TabPanel from 'primevue/tabpanel'
import TabPanels from 'primevue/tabpanels'
import Tabs from 'primevue/tabs'
import {
  api,
  apiBlob,
  branchPath,
  isExternalUrl,
  money,
  noMetersMessage,
  number,
  periodQuery,
  prevPeriod,
} from '../../api'

const PhotoReading = defineAsyncComponent(() => import('./PhotoReading.vue'))
const props = defineProps(['branch', 'role', 'assistantNavigation'])
const url = branchPath(props.branch)
const period = ref('2026-10')
const resources = ref([])
const resource = ref('')
function followSource() {
  const c=props.assistantNavigation
  if(c?.branch_id!==props.branch)return
  if(c.period)period.value=c.period
  if(resources.value.some(r=>r.resource_id===c.resource_id))resource.value=c.resource_id
}
watch(() => props.assistantNavigation, followSource)
const emit = defineEmits(['context'])
watch([() => props.branch, resource, period], () => emit('context', {branch_id:props.branch,resource_id:resource.value,period:period.value}), {immediate:true})
const usage = ref([])
const loading = ref(true)
const loadError = ref('')
const actionKind = ref('')
const actionError = ref('')
const message = ref('')
const busy = ref(false)
const meter = ref('')
const date = ref('2026-10-31')
const value = ref('')
const readingMethod = ref('manual')
const readingInput = ref(null)
const csvInput = ref(null)
const csvName = ref('')
const draggingCSV = ref(false)
const report = ref(null)
const exportKind = ref('calculation')
const exportFormat = ref('xlsx')
const event = ref({
  kind: 'replacement',
  event_date: '2026-10-31',
  previous_final: '',
  new_initial: '',
})
let request = 0

const current = computed(() => usage.value.at(-1))
const active = computed(() => resources.value.find((r) => r.resource_id === resource.value))
const meters = computed(() =>
  current.value?.period === period.value && current.value?.resource_id === resource.value
    ? current.value.meters : [],
)
const unit = computed(() => active.value?.unit_label || active.value?.unit || '')
const canRecord = computed(() => props.role === 'employee')
const canExport = computed(() => current.value?.period === period.value && !loading.value)
const samplePath = {
  'branch-b': '/examples/readings-branch-b.csv',
  'OPS-47-005': '/examples/readings-tosno.csv',
}[props.branch]
const statuses = {
  complete: 'Полные данные',
  missing_reading: 'Нет замера на границе месяца',
  negative_delta: 'Нужно сверить отрицательную разницу',
  missing_tariff: 'Нет применимого тарифа',
  tariff_boundary: 'Нет замера на границе смены тарифа',
  incomplete_quantity: 'Расход не подтверждён',
}
const rowStatuses = {
  inserted: 'Добавлена',
  updated: 'Изменена',
  unchanged: 'Совпала',
  rejected: 'Отклонена',
}
const eventNames = { replacement: 'Замена счётчика', reset: 'Сброс счётчика' }
const decimalInput = (input) => input.trim().replace(',', '.')

function calculationIssue(item) {
  const reason = item.coverage === 'complete' ? item.cost_status : item.coverage
  return reason === 'complete' ? '' : statuses[reason]
}

watch([resource, period, meter], () => {
  value.value = ''
  event.value.previous_final = ''
  event.value.new_initial = ''
  if (['reading', 'event'].includes(actionKind.value)) {
    actionError.value = ''
    message.value = ''
  }
})

async function load() {
  const id = ++request
  const requestedResource = resource.value
  const requestedPeriod = period.value
  if (!requestedResource || !requestedPeriod) {
    usage.value = []
    loading.value = false
    return
  }
  loading.value = true
  loadError.value = ''
  try {
    const previous = prevPeriod(requestedPeriod)
    const periods = previous ? [previous, requestedPeriod] : [requestedPeriod]
    const result = await Promise.all(
      periods.map((p) => api(url + '/calculation' + periodQuery(p, requestedResource))),
    )
    if (id !== request) return
    usage.value = result
    if (!meters.value.some((item) => item.meter_id === meter.value)) {
      meter.value = meters.value[0]?.meter_id || ''
    }
  } catch (err) {
    if (id !== request) return
    usage.value = []
    loadError.value = err.status === 404 ? noMetersMessage(requestedResource) : err.message
  } finally {
    if (id === request) loading.value = false
  }
}

onMounted(async () => {
  try {
    resources.value = await api(url + '/metering/resources')
    resource.value = resources.value[0]?.resource_id || ''
    followSource()
    await load()
  } catch (err) {
    loadError.value = err.message
    loading.value = false
  }
})

function changePeriod() {
  if (period.value) {
    const [year, month] = period.value.split('-').map(Number)
    const last = new Date(Date.UTC(2000 + (year % 400), month, 0)).getUTCDate()
    date.value = `${period.value}-${last}`
    event.value.event_date = date.value
  }
  load()
}

async function runAction(kind, action) {
  busy.value = true
  actionKind.value = kind
  actionError.value = ''
  message.value = ''
  try {
    await action()
  } catch (err) {
    actionError.value = err.message
  } finally {
    busy.value = false
  }
}

function saveReading() {
  return runAction('reading', async () => {
    const result = await api(url + '/reading', {
      method: 'PUT',
      body: { meter_id: meter.value, reading_date: date.value, value: decimalInput(value.value) },
    })
    message.value = result.unchanged ? 'Показание уже сохранено' : 'Показание сохранено'
    value.value = ''
    await load()
  })
}

function selectCSV(input) {
  const file = input.files[0]
  input.value = ''
  if (file) return importFile(file)
}

function dropCSV(files) {
  draggingCSV.value = false
  if (busy.value || !files.length) return
  if (files.length !== 1) {
    rejectCSV('Загрузите один CSV-файл за раз.')
    return
  }
  return importFile(files[0])
}

function importFile(file) {
  if (file.type !== 'text/csv' && !/\.csv$/i.test(file.name)) {
    rejectCSV('Выберите файл в формате CSV.')
    return
  }
  if (file.size > 2 * 1024 * 1024) {
    rejectCSV('Размер CSV-файла должен быть не больше 2 МБ.')
    return
  }
  return importReadings(file.name, () => file)
}

function rejectCSV(reason) {
  actionKind.value = 'csv'
  actionError.value = reason
}

function importDemo() {
  return importReadings(samplePath.split('/').at(-1), async () => {
    const response = await fetch(samplePath)
    if (!response.ok) throw new Error('Не удалось загрузить пример CSV.')
    return response.blob()
  })
}

function importReadings(filename, source) {
  csvName.value = filename
  report.value = null
  return runAction('csv', async () => {
    try {
      report.value = await api(url + '/readings/import-report', { method: 'POST', csv: true, body: await source() })
    } catch (err) {
      csvName.value = ''
      throw err
    }
    await load()
  })
}

async function usePhotoReading(reading) {
  date.value = reading.reading_date
  value.value = reading.value
  readingMethod.value = 'manual'
  await nextTick()
  readingInput.value?.focus()
}

function saveEvent() {
  return runAction('event', async () => {
    const result = await api(url + '/meter-events', {
      method: 'POST',
      body: {
        ...event.value,
        meter_id: meter.value,
        previous_final: decimalInput(event.value.previous_final),
        new_initial: decimalInput(event.value.new_initial),
      },
    })
    message.value = result.unchanged ? 'Событие уже записано' : 'Событие сохранено, расчёты обновлены'
    event.value.previous_final = ''
    event.value.new_initial = ''
    await load()
  })
}

function download() {
  return runAction('export', async () => {
    const query = new URLSearchParams({
      resource_id: resource.value, period: period.value, kind: exportKind.value, format: exportFormat.value,
    })
    const blob = await apiBlob(url + '/metering/export?' + query)
    const objectURL = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = objectURL
    link.download = `metering-${exportKind.value}-${period.value}.${exportFormat.value}`
    link.click()
    setTimeout(() => URL.revokeObjectURL(objectURL), 0)
  })
}
</script>

<template>
  <div class="panel metering-filters">
    <div class="fields toolbar">
      <label>Ресурс
        <select v-model="resource" :disabled="!resources.length || busy" @change="load">
          <option v-for="item in resources" :key="item.resource_id" :value="item.resource_id">
            {{ item.name }} · {{ item.unit_label }}
          </option>
        </select>
      </label>
      <label>Расчётный месяц
        <input v-model="period" type="month" :disabled="!resources.length || busy" @change="changePeriod" />
      </label>
    </div>
  </div>

  <section v-if="canRecord && resources.length" class="panel metering-write" aria-labelledby="reading-heading">
    <h2 id="reading-heading">Показания прибора</h2>
    <Tabs v-model:value="readingMethod" unstyled>
      <TabList :pt="{ tabList: { class: 'reading-methods', 'aria-label': 'Способ передачи показаний' }, activeBar: { hidden: true } }">
        <Tab value="manual" class="reading-tab">Вручную</Tab>
        <Tab value="photo" class="reading-tab">По фото</Tab>
        <Tab value="csv" class="reading-tab">Из CSV</Tab>
      </TabList>
      <TabPanels>
        <TabPanel value="manual" class="reading-panel">
          <p v-if="loading && !meters.length" class="reading-help" role="status">Загружаем приборы…</p>
          <template v-else-if="meters.length">
            <form @submit.prevent="saveReading">
              <div class="reading-fields">
                <label>Прибор
                  <select v-model="meter" :disabled="busy"><option v-for="item in meters" :key="item.meter_id" :value="item.meter_id">{{ item.meter_id }}</option></select>
                </label>
                <label>Дата замера<input v-model="date" type="date" required /></label>
                <label>Накопительное значение, {{ unit }}<input ref="readingInput" v-model="value" inputmode="decimal" required
                  :aria-describedby="actionKind === 'reading' && actionError ? 'reading-error' : undefined" /></label>
              </div>
              <div class="reading-actions">
                <Button type="submit" label="Сохранить показание" :disabled="busy || loading" />
                <p>Замер за ту же дату обновит предыдущее значение.</p>
              </div>
              <p v-if="actionKind === 'reading' && actionError" id="reading-error" class="notice notice-error" role="alert">{{ actionError }}</p>
              <p v-if="actionKind === 'reading' && message" role="status">{{ message }}</p>
            </form>

            <details class="counter-event">
              <summary>Замена или сброс счётчика</summary>
              <form @submit.prevent="saveEvent">
                <p>Укажите два показания на конец дня: последнее по старой шкале и первое по новой.</p>
                <div class="fields">
                  <label>Прибор
                    <select v-model="meter" :disabled="busy"><option v-for="item in meters" :key="item.meter_id" :value="item.meter_id">{{ item.meter_id }}</option></select>
                  </label>
                  <label>Событие
                    <select v-model="event.kind"><option v-for="(label, kind) in eventNames" :key="kind" :value="kind">{{ label }}</option></select>
                  </label>
                  <label>Дата события<input v-model="event.event_date" type="date" required /></label>
                  <label>Последнее показание, {{ unit }}<input v-model="event.previous_final" inputmode="decimal" required /></label>
                  <label>Первое показание, {{ unit }}<input v-model="event.new_initial" inputmode="decimal" required /></label>
                  <Button type="submit" label="Зафиксировать событие" :disabled="busy || loading" />
                </div>
                <p v-if="actionKind === 'event' && actionError" class="notice notice-error" role="alert">{{ actionError }}</p>
                <p v-if="actionKind === 'event' && message" role="status">{{ message }}</p>
              </form>
            </details>
          </template>
          <p v-else class="reading-help">{{ loadError || 'Выберите ресурс и месяц, чтобы указать прибор.' }}</p>
        </TabPanel>

        <TabPanel value="photo" class="reading-panel">
          <p v-if="loading && !meters.length" class="reading-help" role="status">Загружаем приборы…</p>
          <template v-else-if="meter && meters.length">
            <label class="reading-meter">Прибор
              <select v-model="meter" :disabled="busy || loading">
                <option v-for="item in meters" :key="item.meter_id" :value="item.meter_id">{{ item.meter_id }}</option>
              </select>
            </label>
            <PhotoReading :branch-path="url" :meter="meter" :resource="resource" :period="period"
              :disabled="busy || loading" :active="readingMethod === 'photo'" @use-reading="usePhotoReading" />
          </template>
          <p v-else class="reading-help">{{ loadError || 'Выберите ресурс и месяц, чтобы указать прибор.' }}</p>
        </TabPanel>

        <TabPanel value="csv" class="reading-panel">
          <div class="csv-dropzone" :class="{ dragging: draggingCSV }" @dragover.prevent="draggingCSV = !busy"
            @dragleave="draggingCSV = false" @drop.prevent="dropCSV($event.dataTransfer.files)">
            <div class="csv-dropzone-copy">
              <strong>Загрузите показания из CSV</strong>
              <p id="csv-rules"><span class="csv-drag-hint">Перетащите сюда один файл или выберите его. </span>CSV до 2 МБ.</p>
            </div>
            <input ref="csvInput" hidden type="file" accept=".csv,text/csv" aria-label="Файл с показаниями CSV"
              :disabled="busy" @change="selectCSV($event.target)" />
            <Button type="button" label="Выбрать CSV" aria-describedby="csv-rules" :disabled="busy" @click="csvInput?.click()" />
          </div>

          <div v-if="samplePath" class="import-example reading-actions">
            <Button type="button" label="Импортировать пример" severity="secondary" :disabled="busy" @click="importDemo" />
            <a :href="samplePath" download>Скачать пример CSV</a>
          </div>
          <p v-if="actionKind === 'csv' && actionError" class="notice notice-error" role="alert">{{ actionError }}</p>
          <p v-if="csvName && busy && !report" class="reading-help" role="status">Импортируем {{ csvName }}…</p>
          <div v-if="report" class="import-report">
            <h3>Результат импорта</h3>
            <p class="reading-help">{{ csvName }}</p>
            <div class="import-counts" role="status">
              <p class="import-count inserted">Добавлено <strong>{{ report.inserted }}</strong></p>
              <p class="import-count">Совпало <strong>{{ report.unchanged }}</strong></p>
              <p class="import-count rejected">Отклонено <strong>{{ report.rejected }}</strong></p>
            </div>
            <div class="metering-table" role="region" aria-label="Строки отчёта импорта" tabindex="0">
              <table>
                <thead><tr><th scope="col">Строка</th><th scope="col">Прибор</th><th scope="col">Дата</th><th scope="col">Статус</th><th scope="col">Подробности</th></tr></thead>
                <tbody>
                  <tr v-for="(row, index) in report.rows" :key="index">
                    <td>{{ row.line }}</td><td>{{ row.meter_id || '—' }}</td><td>{{ row.reading_date || '—' }}</td>
                    <td><span :class="['metering-status', row.status]">{{ rowStatuses[row.status] }}</span></td>
                    <td>{{ row.message || '—' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </TabPanel>
      </TabPanels>
    </Tabs>
  </section>

  <section class="panel metering" :aria-busy="loading" aria-labelledby="usage-heading">
    <h2 id="usage-heading">Расход и стоимость</h2>
    <p v-if="loadError" role="alert">{{ loadError }}</p>
    <p v-else-if="loading" role="status">Загружаем расчёт…</p>
    <p v-else-if="!resources.length">У отделения пока нет приборов учёта.</p>
    <p v-else-if="!period">Выберите расчётный месяц.</p>
    <template v-else>
      <div class="metering-table">
        <table>
          <thead>
            <tr><th scope="col">Месяц</th><th scope="col">Расход</th><th scope="col">Стоимость</th></tr>
          </thead>
          <tbody>
            <tr v-for="item in usage" :key="item.period" :class="{ 'current-period': item.period === period }">
              <td>{{ item.period }}</td>
              <td><template v-if="item.quantity != null">{{ number(item.quantity) }} {{ unit }}</template><template v-else>—</template></td>
              <td><template v-if="item.cost_rub != null">{{ money(item.cost_rub) }}</template><template v-else>—</template></td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="current && calculationIssue(current)" class="notice calculation-issue">
        {{ period }} · {{ calculationIssue(current) }}
      </p>

      <details v-for="item in usage" :key="item.calculation_id">
        <summary>Приборы и тарифы · {{ item.period }}</summary>
        <div v-for="contribution in item.meters" :key="contribution.meter_id">
          <strong>{{ contribution.meter_id }}</strong>
          <p v-for="reading in contribution.readings" :key="reading.reading_date">
            {{ reading.reading_date }} · {{ number(reading.value) }} {{ unit }}
          </p>
          <p v-for="change in contribution.counter_events" :key="change.event_date">
            {{ eventNames[change.kind] }} · {{ change.event_date }} · закрывающее {{ number(change.previous_final) }} →
            начальное {{ number(change.new_initial) }} {{ unit }}
          </p>
          <p v-for="tariff in contribution.tariffs" :key="tariff.tariff_id">
            {{ money(tariff.rate_rub_per_unit) }}/{{ unit }} · {{ tariff.valid_from }} — {{ tariff.valid_until }} (до)
            · {{ tariff.consumer_category }} · {{ tariff.includes_vat ? 'с НДС' : 'без НДС' }} ·
            <a v-if="isExternalUrl(tariff.source)" :href="tariff.source" target="_blank" rel="noopener noreferrer">Источник</a>
            <span v-else>Источник: {{ tariff.source }}</span>
          </p>
          <p v-if="calculationIssue(contribution)" class="notice">
            {{ calculationIssue(contribution) }}
          </p>
        </div>
      </details>

      <form v-if="canExport" class="fields metering-actions" @submit.prevent="download">
        <label>Выгрузить
          <select v-model="exportKind"><option value="calculation">Расчёт</option><option value="readings">Показания</option></select>
        </label>
        <label>Формат
          <select v-model="exportFormat"><option value="xlsx">Excel (.xlsx)</option><option value="csv">CSV</option></select>
        </label>
        <Button type="submit" label="Скачать" :disabled="busy" />
      </form>
      <p v-if="actionKind === 'export' && actionError" class="notice notice-error" role="alert">{{ actionError }}</p>
    </template>
  </section>
</template>

<style scoped>
.metering-table { overflow-x: auto; }
.metering-table td { font-variant-numeric: tabular-nums; }
.metering .current-period { background: var(--blue-soft); font-weight: 600; }
.metering-filters .toolbar { justify-content: flex-start; margin: 0; }
.metering-filters .toolbar label { margin: 0; }
.metering-filters .toolbar label:first-child { min-width: min(225px, 100%); }
.metering details { padding: 11px 13px; border: 1px solid var(--stroke); border-radius: 10px; }
.metering details > div { margin-top: 10px; }
.metering-actions { margin-top: 16px; }
.metering-write h2, .metering h2 { margin: 0 0 16px; }
.calculation-issue { margin: 12px 0; }
:deep(.reading-methods) {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 4px;
  max-width: 440px;
  padding: 4px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
}
.reading-tab {
  min-height: 44px;
  padding: 6px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--ink);
  font-size: 14px;
  font-weight: 600;
}
.reading-tab:hover { background: var(--blue-soft); }
.reading-tab[aria-selected='true'] { border-color: var(--stroke); background: var(--surface); color: var(--accent); box-shadow: 0 1px 3px #161e7614; }
:deep(.reading-panel) { min-width: 0; padding-block-start: 20px; }
.reading-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(185px, 100%), 1fr)); gap: 12px; }
.reading-fields label, .reading-meter { margin: 0; }
.reading-meter { max-width: 300px; margin-bottom: 16px; }
.reading-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 16px; }
.reading-actions p, .reading-help { color: var(--muted); font-size: 14px; }
.counter-event { margin-top: 10px; border-top: 1px solid var(--stroke); padding-top: 14px; }
.csv-dropzone {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
  padding: 16px;
  border: 1px dashed var(--control-stroke);
  border-radius: 12px;
  background: var(--surface-soft);
}
.csv-dropzone.dragging { border-color: var(--action); background: var(--blue-soft); }
.csv-dropzone-copy p { margin: 4px 0 0; color: var(--muted); font-size: 14px; }
.csv-dropzone .p-button, .import-example .p-button { margin: 0; }
.import-example, .import-report { margin-top: 14px; }
.import-report h3 { margin: 0; }
.import-report .reading-help { margin: 4px 0; overflow-wrap: anywhere; }
.import-counts { display: flex; flex-wrap: wrap; gap: 6px; margin-block: 10px; }
.import-count, .metering-status { display: inline-block; padding: 2px 8px; border-radius: 8px; background: var(--canvas); color: var(--ink); }
.import-count { margin: 0; padding: 5px 8px; font-size: 13px; }
.import-count strong { margin-left: 3px; font-variant-numeric: tabular-nums; }
.inserted { background: var(--success-bg); color: var(--success-ink); }
.rejected { background: var(--danger-bg); color: var(--danger-ink); }
@media (pointer: coarse) { .csv-drag-hint { display: none; } }
</style>
