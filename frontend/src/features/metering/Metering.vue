<script setup>
import { computed, defineAsyncComponent, nextTick, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Tab from 'primevue/tab'
import TabList from 'primevue/tablist'
import TabPanel from 'primevue/tabpanel'
import TabPanels from 'primevue/tabpanels'
import Tabs from 'primevue/tabs'
import Tag from 'primevue/tag'
import { useToast } from 'primevue/usetoast'
import {
  api,
  apiBlob,
  branchPath,
  clarificationForCalculation,
  isExternalUrl,
  money,
  noMetersMessage,
  number,
  periodQuery,
  prevPeriod,
  shiftPeriod,
} from '../../api'
import MonthlyTrendChart from '../../components/charts/MonthlyTrendChart.vue'
import AppIcon from '../../components/AppIcon.vue'

const PhotoReading = defineAsyncComponent(() => import('./PhotoReading.vue'))
const props = defineProps(['branch', 'role', 'assistantNavigation'])
const toast = useToast()
const url = branchPath(props.branch)
const period = ref('2026-10')
const chartAnchorPeriod = ref('2026-10')
const resources = ref([])
const resource = ref('')
function syncPeriodDates() {
  if (!period.value) return
  const [year, month] = period.value.split('-').map(Number)
  const last = new Date(Date.UTC(2000 + (year % 400), month, 0)).getUTCDate()
  date.value = `${period.value}-${String(last).padStart(2, '0')}`
  event.value.event_date = date.value
}
function followSource(reload = false) {
  const c = props.assistantNavigation
  if (c?.branch_id !== props.branch) return
  let changed = false
  if (c.period && c.period !== period.value) {
    period.value = c.period
    changed = true
  }
  if (resources.value.some((r) => r.resource_id === c.resource_id) && resource.value !== c.resource_id) {
    resource.value = c.resource_id
    changed = true
  }
  if (changed) syncPeriodDates()
  if (reload && changed) load()
}
watch(() => props.assistantNavigation, () => followSource(true))
const emit = defineEmits(['context'])
watch([() => props.branch, resource, period], () => emit('context', {branch_id:props.branch,resource_id:resource.value,period:period.value}), {immediate:true})
const usage = ref([])
const history = ref([])
const alerts = ref([])
const clarifications = ref([])
const clarifyDraft = ref({ key: '', action: '', note: '' })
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
    ? current.value.meters
    : [],
)
const resourceOptions = computed(() =>
  resources.value.map((r) => ({ ...r, label: `${r.name} · ${r.unit_label}` })),
)
const eventOptions = [
  { value: 'replacement', label: 'Замена счётчика' },
  { value: 'reset', label: 'Сброс счётчика' },
]
const exportKindOptions = [
  { value: 'calculation', label: 'Расчёт' },
  { value: 'readings', label: 'Показания' },
]
const exportFormatOptions = [
  { value: 'xlsx', label: 'Excel (.xlsx)' },
  { value: 'csv', label: 'CSV' },
]
const unit = computed(() => active.value?.unit_label || active.value?.unit || '')
const canRecord = computed(() => ['employee', 'branch_manager'].includes(props.role))
const canExport = computed(() => current.value?.period === period.value && !loading.value)
const samplePath = {
  'branch-b': '/examples/readings-branch-b.csv',
  'OPS-47-005': '/examples/readings-tosno.csv',
}[props.branch]
const statuses = {
  complete: 'Полные данные',
  missing_reading: 'Нет замера на границе месяца',
  negative_delta: 'Нужно сверить отрицательную разницу',
  suspicious_zero: 'Нужно уточнить нулевой расход',
  missing_tariff: 'Нет применимого тарифа',
  tariff_boundary: 'Нет замера на границе смены тарифа',
  incomplete_quantity: 'Расход не подтверждён',
}
const clarificationStatusTitles = {
  open: 'Ожидает сверки сотрудником объекта',
  confirmed_zero: 'Нулевой расход подтверждён сотрудником объекта',
  confirmed_context: 'Пояснение сохранено',
  reading_updated: 'Показания обновлены',
  escalated: 'Передано в эксплуатацию',
}
const clarifyAlert = computed(() => alerts.value.find((a) => a.queue === 'clarify_data') || null)
const openClarifications = computed(() => clarifications.value.filter((c) => c.status === 'open'))
const currentClarification = computed(() => clarificationForCalculation(clarifications.value, {
  resource_id: resource.value,
  period: period.value,
  calculation_id: current.value?.calculation_id,
}))
const rowStatuses = {
  inserted: 'Добавлена',
  updated: 'Изменена',
  unchanged: 'Совпала',
  rejected: 'Отклонена',
}
const eventNames = { replacement: 'Замена счётчика', reset: 'Сброс счётчика' }
const decimalInput = (input) => input.trim().replace(',', '.')

const chartSeries = computed(() => {
  const byPeriod = new Map()
  for (const row of history.value) byPeriod.set(row.period, row)
  for (const row of usage.value) {
    if (row?.period) byPeriod.set(row.period, row)
  }
  return [...byPeriod.values()].sort((a, b) => a.period.localeCompare(b.period))
})

function calculationIssue(item) {
  if (item.coverage !== 'complete') return statuses[item.coverage]
  if (item.period === period.value && clarifyAlert.value?.reason_code === 'suspicious_zero') {
    return statuses.suspicious_zero
  }
  return item.cost_status === 'complete' ? '' : statuses[item.cost_status]
}

function calculationSeverity(item) {
  if (calculationIssue(item)) return 'warn'
  if (item.period === period.value && currentClarification.value?.status === 'confirmed_zero') return 'info'
  return 'success'
}

function calculationLabel(item) {
  const issue = calculationIssue(item)
  if (issue) return issue
  if (item.period === period.value && currentClarification.value?.status === 'confirmed_zero') {
    return 'Нулевой расход подтверждён сотрудником объекта'
  }
  return 'Полные данные'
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
    history.value = []
    loading.value = false
    return
  }
  loading.value = true
  loadError.value = ''
  try {
    const previous = prevPeriod(requestedPeriod)
    const periods = previous ? [previous, requestedPeriod] : [requestedPeriod]
    const anchorMin = shiftPeriod(chartAnchorPeriod.value, -11) || ''
    if (requestedPeriod > chartAnchorPeriod.value || (anchorMin && requestedPeriod < anchorMin)) {
      chartAnchorPeriod.value = requestedPeriod
    }
    const toPeriod = chartAnchorPeriod.value
    const fromPeriod = shiftPeriod(toPeriod, -11) || previous || toPeriod
    const [result, hist, alertRows, clarifyRows] = await Promise.all([
      Promise.all(periods.map((p) => api(url + '/calculation' + periodQuery(p, requestedResource)))),
      api(
        url +
          '/usage?resource_id=' +
          encodeURIComponent(requestedResource) +
          '&from=' +
          encodeURIComponent(fromPeriod) +
          '&to=' +
          encodeURIComponent(toPeriod),
      ).catch(() => []),
      api(url + '/alerts' + periodQuery(requestedPeriod, requestedResource)).catch(() => []),
      api(url + '/clarifications').catch(() => []),
    ])
    if (id !== request) return
    usage.value = result
    history.value = Array.isArray(hist) ? hist : []
    alerts.value = Array.isArray(alertRows) ? alertRows : []
    clarifications.value = Array.isArray(clarifyRows) ? clarifyRows : []
    if (!meters.value.some((item) => item.meter_id === meter.value)) {
      meter.value = meters.value[0]?.meter_id || ''
    }
  } catch (err) {
    if (id !== request) return
    usage.value = []
    history.value = []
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

function selectPeriod(nextPeriod) {
  if (!nextPeriod || nextPeriod === period.value) return
  period.value = nextPeriod
  changePeriod()
}

function stepPeriod(delta) {
  const next = shiftPeriod(period.value, delta)
  if (next) selectPeriod(next)
}

function changePeriod() {
  syncPeriodDates()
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
    toast.add({
      severity: result.unchanged ? 'info' : 'success',
      summary: message.value,
      detail: `${meter.value} · ${date.value}`,
      life: 2800,
    })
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
      toast.add({
        severity: report.value.rejected ? 'warn' : 'success',
        summary: 'Импорт CSV завершён',
        detail: `Добавлено: ${report.value.inserted}, совпало: ${report.value.unchanged}, отклонено: ${report.value.rejected}`,
        life: 3600,
      })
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
  readingInput.value?.$el?.focus?.() || readingInput.value?.focus?.()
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
    toast.add({ severity: 'success', summary: message.value, life: 3000 })
    event.value.previous_final = ''
    event.value.new_initial = ''
    await load()
  })
}

function focusClarificationReading(item) {
  if (item.resource_id && item.resource_id !== resource.value) {
    resource.value = item.resource_id
  }
  if (item.period && item.period !== period.value) {
    period.value = item.period
    syncPeriodDates()
  }
  load()
  readingMethod.value = 'manual'
  nextTick(() => readingInput.value?.$el?.focus?.())
}

function openClarifyDraft(item, action) {
  const key = `${item.resource_id}:${item.period}`
  if (clarifyDraft.value.key === key && clarifyDraft.value.action === action) {
    clarifyDraft.value = { key: '', action: '', note: '' }
    return
  }
  clarifyDraft.value = { key, action, note: '' }
}

function submitClarification(item, action, note = '') {
  return runAction('clarify', async () => {
    const endpoint = item.clarification_id
      ? `${url}/clarifications/${item.clarification_id}/resolve`
      : `${url}/clarifications/resolve`
    const saved = await api(endpoint, {
      method: 'POST',
      body: {
        ...(item.clarification_id ? {} : { resource_id: item.resource_id, period: item.period }),
        action,
        note: note.trim(),
      },
    })
    clarifyDraft.value = { key: '', action: '', note: '' }
    message.value = clarificationStatusTitles[saved.status] || 'Решение сохранено'
    toast.add({
      severity: saved.status === 'escalated' ? 'warn' : 'success',
      summary: message.value,
      detail: `${item.resource_id} · ${item.period}`,
      life: 3200,
    })
    await load()
  })
}

function download() {
  return runAction('export', async () => {
    const query = new URLSearchParams({
      resource_id: resource.value,
      period: period.value,
      kind: exportKind.value,
      format: exportFormat.value,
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
    <div class="metering-filter-grid">
      <label>
        Ресурс
        <Select
          v-model="resource"
          :options="resourceOptions"
          optionLabel="label"
          optionValue="resource_id"
          :disabled="!resources.length || busy"
          placeholder="Выберите ресурс"
          @change="load"
        />
      </label>
      <div class="period-field">
        <label for="metering-period-input">Расчётный месяц</label>
        <div class="period-stepper">
          <button
            type="button"
            class="quiet-button step-btn"
            aria-label="Предыдущий месяц"
            :disabled="!resources.length || busy"
            @click="stepPeriod(-1)"
          >
            <AppIcon name="arrowLeft" :size="15" />
          </button>
          <input
            id="metering-period-input"
            v-model="period"
            type="month"
            :disabled="!resources.length || busy"
            @change="changePeriod"
          />
          <button
            type="button"
            class="quiet-button step-btn"
            aria-label="Следующий месяц"
            :disabled="!resources.length || busy"
            @click="stepPeriod(1)"
          >
            <AppIcon name="arrowRight" :size="15" />
          </button>
        </div>
      </div>
      <div v-if="current" class="filter-status-box">
        <small>Статус расчёта</small>
        <Tag
          :value="calculationLabel(current)"
          :severity="calculationSeverity(current)"
        />
      </div>
    </div>
  </div>

  <div v-if="current && !loadError && !loading" class="kpi-grid">
    <div class="kpi-card">
      <small>Расход · {{ current.period }}</small>
      <strong>{{ current.quantity != null ? `${number(current.quantity)} ${unit}` : 'Нет данных' }}</strong>
    </div>
    <div class="kpi-card">
      <small>Стоимость · {{ current.period }}</small>
      <strong>{{ current.cost_rub != null ? money(current.cost_rub) : 'Нет точной суммы' }}</strong>
    </div>
    <div class="kpi-card">
      <small>Приборов учёта в расчёте</small>
      <strong>{{ current.meters?.length || 0 }}</strong>
    </div>
  </div>

  <section
    v-if="openClarifications.length || (canRecord && clarifyAlert?.reason_code === 'suspicious_zero') || (currentClarification && currentClarification.status !== 'open')"
    class="panel clarify-panel"
    aria-label="Сверка и уточнение данных"
  >
    <div class="clarify-head">
      <div>
        <h2>Сверка и уточнение данных</h2>
        <p class="reading-help">
          Обрабатывается сотрудником или руководителем объекта без вызова службы эксплуатации; при неисправности счётчика передайте заявку в эксплуатацию.
        </p>
      </div>
    </div>
    <p v-if="actionKind === 'clarify' && actionError" class="notice notice-error" role="alert">{{ actionError }}</p>
    <p v-else-if="actionKind === 'clarify' && message" class="notice notice-info" role="status">{{ message }}</p>

    <article
      v-if="!openClarifications.some((c) => c.resource_id === resource && c.period === period) && clarifyAlert?.reason_code === 'suspicious_zero'"
      class="clarify-card"
    >
      <div class="clarify-card-head">
        <Tag value="Подозрительный ноль" severity="warn" />
        <strong>{{ active?.name || resource }} · {{ period }}</strong>
      </div>
      <p>{{ clarifyAlert.recommendation }}</p>
      <div v-if="canRecord" class="clarify-actions">
        <Button
          type="button"
          label="Подтвердить нулевой расход"
          size="small"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="openClarifyDraft({ resource_id: resource, period }, 'confirm_zero')"
        />
        <Button
          type="button"
          label="Передать в эксплуатацию"
          size="small"
          severity="warn"
          outlined
          :disabled="busy"
          @click="openClarifyDraft({ resource_id: resource, period }, 'escalate')"
        />
      </div>
      <form
        v-if="canRecord && clarifyDraft.key === `${resource}:${period}`"
        class="clarify-form"
        @submit.prevent="submitClarification({ resource_id: resource, period }, clarifyDraft.action, clarifyDraft.note)"
      >
        <label>
          {{ clarifyDraft.action === 'confirm_zero' ? 'Причина нулевого расхода (например, закрытие/простой объекта)' : 'Комментарий для службы эксплуатации' }}
          <InputText v-model="clarifyDraft.note" maxlength="1000" :required="clarifyDraft.action === 'confirm_zero'" placeholder="Опишите причину…" />
        </label>
        <div class="clarify-form-actions">
          <Button
            type="submit"
            :label="clarifyDraft.action === 'confirm_zero' ? 'Сохранить подтверждение' : 'Отправить в эксплуатацию'"
            size="small"
            :disabled="busy || (clarifyDraft.action === 'confirm_zero' && !clarifyDraft.note.trim())"
          />
          <Button type="button" label="Отмена" size="small" severity="secondary" text @click="clarifyDraft.key = ''" />
        </div>
      </form>
    </article>

    <article v-for="item in openClarifications" :key="item.clarification_id" class="clarify-card">
      <div class="clarify-card-head">
        <Tag :value="item.source_queue === 'check_consumption' ? 'Пояснить рост' : 'Сверка показаний'" severity="info" />
        <strong>{{ resources.find((r) => r.resource_id === item.resource_id)?.name || item.resource_id }} · {{ item.period }}</strong>
      </div>
      <p>{{ item.prompt }}</p>
      <div v-if="canRecord" class="clarify-actions">
        <Button
          type="button"
          label="Внести показание"
          size="small"
          outlined
          :disabled="busy"
          @click="focusClarificationReading(item)"
        />
        <Button
          v-if="item.reason_code === 'suspicious_zero'"
          type="button"
          label="Подтвердить ноль"
          size="small"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="openClarifyDraft(item, 'confirm_zero')"
        />
        <Button
          v-if="item.source_queue === 'check_consumption'"
          type="button"
          label="Пояснить причину (ремонт / расширение)"
          size="small"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="openClarifyDraft(item, 'confirm_context')"
        />
        <Button
          type="button"
          label="Передать в эксплуатацию"
          size="small"
          severity="warn"
          outlined
          :disabled="busy"
          @click="openClarifyDraft(item, 'escalate')"
        />
      </div>
      <form
        v-if="canRecord && clarifyDraft.key === `${item.resource_id}:${item.period}`"
        class="clarify-form"
        @submit.prevent="submitClarification(item, clarifyDraft.action, clarifyDraft.note)"
      >
        <label>
          {{
            clarifyDraft.action === 'confirm_zero'
              ? 'Почему расход равен 0 (простой/закрытие объекта)'
              : clarifyDraft.action === 'confirm_context'
                ? 'Причина изменения расхода (ремонт, новые помещения, оборудование)'
                : 'Что неисправно / что проверить службе эксплуатации'
          }}
          <InputText
            v-model="clarifyDraft.note"
            maxlength="1000"
            :required="clarifyDraft.action !== 'escalate'"
            placeholder="Короткий комментарий…"
          />
        </label>
        <div class="clarify-form-actions">
          <Button
            type="submit"
            :label="clarifyDraft.action === 'escalate' ? 'Создать заявку в эксплуатацию' : 'Сохранить ответ'"
            size="small"
            :disabled="busy || (clarifyDraft.action !== 'escalate' && !clarifyDraft.note.trim())"
          />
          <Button type="button" label="Отмена" size="small" severity="secondary" text @click="clarifyDraft.key = ''" />
        </div>
      </form>
    </article>

    <p v-if="currentClarification && currentClarification.status !== 'open'" class="notice notice-info">
      {{ period }} · {{ clarificationStatusTitles[currentClarification.status] || currentClarification.status }}
      <template v-if="currentClarification.resolution_note"> — {{ currentClarification.resolution_note }}</template>
    </p>
  </section>

  <section v-if="canRecord && resources.length" class="panel metering-write" aria-labelledby="reading-heading">
    <h2 id="reading-heading">Передача показаний</h2>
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
                <label>
                  Прибор
                  <Select
                    v-model="meter"
                    :options="meters"
                    optionLabel="meter_id"
                    optionValue="meter_id"
                    :disabled="busy"
                  />
                </label>
                <label>
                  Дата замера
                  <input v-model="date" type="date" required />
                </label>
                <label>
                  Накопительное значение, {{ unit }}
                  <InputText
                    ref="readingInput"
                    v-model="value"
                    inputmode="decimal"
                    placeholder="Например: 1268"
                    required
                    :aria-describedby="actionKind === 'reading' && actionError ? 'reading-error' : undefined"
                  />
                </label>
              </div>
              <div class="reading-actions">
                <Button type="submit" label="Сохранить показание" :disabled="busy || loading" />
                <p>Замер за ту же дату обновит предыдущее значение.</p>
              </div>
              <p v-if="actionKind === 'reading' && actionError" id="reading-error" class="notice notice-error" role="alert">{{ actionError }}</p>
              <p v-if="actionKind === 'reading' && message" class="notice notice-info" role="status">{{ message }}</p>
            </form>

            <details class="counter-event">
              <summary>Замена или сброс счётчика</summary>
              <form @submit.prevent="saveEvent">
                <p class="reading-help">Укажите два показания на конец дня: последнее по старой шкале и первое по новой.</p>
                <div class="event-fields">
                  <label>
                    Прибор
                    <Select
                      v-model="meter"
                      :options="meters"
                      optionLabel="meter_id"
                      optionValue="meter_id"
                      :disabled="busy"
                    />
                  </label>
                  <label>
                    Событие
                    <Select
                      v-model="event.kind"
                      :options="eventOptions"
                      optionLabel="label"
                      optionValue="value"
                    />
                  </label>
                  <label>Дата события<input v-model="event.event_date" type="date" required /></label>
                  <label>Последнее показание, {{ unit }}<InputText v-model="event.previous_final" inputmode="decimal" required /></label>
                  <label>Первое показание, {{ unit }}<InputText v-model="event.new_initial" inputmode="decimal" required /></label>
                </div>
                <div class="reading-actions">
                  <Button type="submit" label="Зафиксировать событие" severity="secondary" :disabled="busy || loading" />
                </div>
                <p v-if="actionKind === 'event' && actionError" class="notice notice-error" role="alert">{{ actionError }}</p>
                <p v-if="actionKind === 'event' && message" class="notice notice-info" role="status">{{ message }}</p>
              </form>
            </details>
          </template>
          <p v-else class="reading-help">{{ loadError || 'Выберите ресурс и месяц, чтобы указать прибор.' }}</p>
        </TabPanel>

        <TabPanel value="photo" class="reading-panel">
          <p v-if="loading && !meters.length" class="reading-help" role="status">Загружаем приборы…</p>
          <template v-else-if="meter && meters.length">
            <label class="reading-meter">
              Прибор
              <Select
                v-model="meter"
                :options="meters"
                optionLabel="meter_id"
                optionValue="meter_id"
                :disabled="busy || loading"
              />
            </label>
            <PhotoReading
              :branch-path="url"
              :meter="meter"
              :resource="resource"
              :period="period"
              :disabled="busy || loading"
              :active="readingMethod === 'photo'"
              @use-reading="usePhotoReading"
            />
          </template>
          <p v-else class="reading-help">{{ loadError || 'Выберите ресурс и месяц, чтобы указать прибор.' }}</p>
        </TabPanel>

        <TabPanel value="csv" class="reading-panel">
          <div
            class="csv-dropzone"
            :class="{ dragging: draggingCSV }"
            @dragover.prevent="draggingCSV = !busy"
            @dragleave="draggingCSV = false"
            @drop.prevent="dropCSV($event.dataTransfer.files)"
          >
            <div class="csv-dropzone-copy">
              <strong>Загрузите показания из CSV</strong>
              <p id="csv-rules"><span class="csv-drag-hint">Перетащите сюда один файл или выберите его. </span>CSV до 2 МБ.</p>
            </div>
            <input
              ref="csvInput"
              hidden
              type="file"
              accept=".csv,text/csv"
              aria-label="Файл с показаниями CSV"
              :disabled="busy"
              @change="selectCSV($event.target)"
            />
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
            <div class="table-wrap" role="region" aria-label="Строки отчёта импорта" tabindex="0">
              <table>
                <thead><tr><th scope="col">Строка</th><th scope="col">Прибор</th><th scope="col">Дата</th><th scope="col">Статус</th><th scope="col">Подробности</th></tr></thead>
                <tbody>
                  <tr v-for="(row, index) in report.rows" :key="index">
                    <td>{{ row.line }}</td>
                    <td>{{ row.meter_id || '—' }}</td>
                    <td>{{ row.reading_date || '—' }}</td>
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
    <div class="toolbar">
      <h2 id="usage-heading">Расход и стоимость</h2>
      <form v-if="canExport" class="export-bar" @submit.prevent="download">
        <Select v-model="exportKind" :options="exportKindOptions" optionLabel="label" optionValue="value" class="export-select" aria-label="Что выгрузить" />
        <Select v-model="exportFormat" :options="exportFormatOptions" optionLabel="label" optionValue="value" class="export-select" aria-label="Формат выгрузки" />
        <Button type="submit" label="Скачать" severity="secondary" outlined size="small" :disabled="busy" />
      </form>
    </div>
    <p v-if="actionKind === 'export' && actionError" class="notice notice-error" role="alert">{{ actionError }}</p>

    <p v-if="loadError" class="notice notice-error" role="alert">{{ loadError }}</p>
    <p v-else-if="loading" class="reading-help" role="status">Загружаем расчёт…</p>
    <p v-else-if="!resources.length">У объекта пока нет приборов учёта.</p>
    <p v-else-if="!period">Выберите расчётный месяц.</p>
    <template v-else>
      <MonthlyTrendChart
        v-if="chartSeries.length >= 2"
        :items="chartSeries"
        :active-period="period"
        :unit="unit"
        @select="selectPeriod"
      />

      <p v-if="current && calculationIssue(current)" class="notice calculation-issue">
        {{ period }} · {{ calculationIssue(current) }}
      </p>

      <div class="table-wrap metering-table">
        <table>
          <thead>
            <tr>
              <th scope="col">Месяц</th>
              <th scope="col">Расход</th>
              <th scope="col">Стоимость</th>
              <th scope="col">Полнота</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in usage" :key="item.period" :class="{ 'current-period': item.period === period }">
              <td>{{ item.period }}</td>
              <td><template v-if="item.quantity != null">{{ number(item.quantity) }} {{ unit }}</template><template v-else>—</template></td>
              <td><template v-if="item.cost_rub != null">{{ money(item.cost_rub) }}</template><template v-else>—</template></td>
              <td>
                <Tag
                  :value="calculationLabel(item)"
                  :severity="calculationSeverity(item)"
                />
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <details v-for="item in usage" :key="item.calculation_id" :open="item.period === period">
        <summary>Приборы и тарифы · {{ item.period }}</summary>
        <div v-for="contribution in item.meters" :key="contribution.meter_id" class="meter-breakdown">
          <strong>{{ contribution.meter_id }}</strong>
          <p v-for="reading in contribution.readings" :key="reading.reading_date">
            {{ reading.reading_date }} · {{ number(reading.value, 6) }} {{ unit }}
          </p>
          <p v-for="change in contribution.counter_events" :key="change.event_date">
            {{ eventNames[change.kind] }} · {{ change.event_date }} · закрывающее {{ number(change.previous_final, 6) }} →
            начальное {{ number(change.new_initial, 6) }} {{ unit }}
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
    </template>
  </section>
</template>

<style scoped>
.metering-filter-grid {
  display: grid;
  grid-template-columns: minmax(210px, 1.2fr) minmax(240px, 1fr) auto;
  align-items: end;
  gap: 14px 18px;
}
.metering-filter-grid label {
  margin: 0;
}
.period-field {
  display: grid;
  gap: 6px;
}
.period-stepper {
  display: flex;
  align-items: center;
  gap: 6px;
}
.period-stepper input {
  flex: 1 1 auto;
  min-width: 140px;
}
.step-btn {
  flex: 0 0 auto;
  min-height: 40px;
  padding: 0 11px;
}
.filter-status-box {
  display: grid;
  gap: 6px;
  justify-items: start;
}
.filter-status-box small {
  font-size: 12px;
}
.metering-table td {
  font-variant-numeric: tabular-nums;
}
.metering .current-period {
  background: var(--blue-soft);
  font-weight: 600;
}
.metering details {
  padding: 12px 14px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
}
.meter-breakdown {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--stroke);
}
.meter-breakdown p {
  margin: 4px 0;
  font-size: 13.5px;
}
.metering-write h2,
.metering h2 {
  margin: 0;
}
.metering-write h2 {
  margin-bottom: 14px;
}
.calculation-issue {
  margin: 12px 0;
}
.export-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.export-select {
  width: auto;
  min-width: 145px;
}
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
  min-height: 42px;
  padding: 6px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--ink);
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
}
.reading-tab:hover {
  background: var(--blue-soft);
}
.reading-tab[aria-selected='true'] {
  border-color: var(--stroke);
  background: var(--surface);
  color: var(--accent);
  box-shadow: 0 1px 3px #161e7614;
}
:deep(.reading-panel) {
  min-width: 0;
  padding-block-start: 18px;
}
.reading-fields,
.event-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(190px, 100%), 1fr));
  gap: 12px;
}
.reading-fields label,
.event-fields label,
.reading-meter {
  margin: 0;
}
.reading-fields :deep(input),
.event-fields :deep(input) {
  width: 100%;
}
.reading-meter {
  max-width: 300px;
  margin-bottom: 16px;
}
.reading-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
  margin-top: 14px;
}
.reading-actions p,
.reading-help {
  color: var(--muted);
  font-size: 13.5px;
  margin: 0;
}
.counter-event {
  margin-top: 16px;
  border-top: 1px solid var(--stroke);
  padding-top: 14px;
}
.counter-event .reading-help {
  margin: 8px 0 12px;
}
.csv-dropzone {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 16px;
  padding: 18px;
  border: 1.5px dashed var(--control-stroke);
  border-radius: 14px;
  background: var(--surface-soft);
}
.csv-dropzone.dragging {
  border-color: var(--action);
  background: var(--blue-soft);
}
.csv-dropzone-copy p {
  margin: 4px 0 0;
  color: var(--muted);
  font-size: 13.5px;
}
.csv-dropzone .p-button,
.import-example .p-button {
  margin: 0;
}
.import-example,
.import-report {
  margin-top: 14px;
}
.import-report h3 {
  margin: 0;
}
.import-report .reading-help {
  margin: 4px 0;
  overflow-wrap: anywhere;
}
.import-counts {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-block: 10px;
}
.import-count,
.metering-status {
  display: inline-block;
  padding: 2px 8px;
  border-radius: 8px;
  background: var(--canvas);
  color: var(--ink);
}
.import-count {
  margin: 0;
  padding: 5px 10px;
  font-size: 13px;
}
.import-count strong {
  margin-left: 3px;
  font-variant-numeric: tabular-nums;
}
.inserted {
  background: var(--success-bg);
  color: var(--success-ink);
}
.rejected {
  background: var(--danger-bg);
  color: var(--danger-ink);
}
.clarify-panel {
  display: grid;
  gap: 12px;
}
.clarify-card {
  padding: 14px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
  display: grid;
  gap: 8px;
}
.clarify-card-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 10px;
}
.clarify-card p {
  margin: 0;
  font-size: 13.5px;
}
.clarify-actions,
.clarify-form-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.clarify-form {
  display: grid;
  gap: 8px;
  padding-top: 6px;
}
.clarify-form label {
  margin: 0;
}
.clarify-form :deep(input) {
  width: 100%;
}
@media (max-width: 820px) {
  .metering-filter-grid {
    grid-template-columns: 1fr;
  }
}
@media (pointer: coarse) {
  .csv-drag-hint {
    display: none;
  }
}
</style>
