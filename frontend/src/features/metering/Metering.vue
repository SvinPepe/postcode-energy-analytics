<script setup>
import { ref, computed, onMounted } from 'vue'
import Button from 'primevue/button'
import {
  api,
  branchPath,
  periodQuery,
  prevPeriod,
  isExternalUrl,
  resourceTitle,
  number,
  money,
  noMetersMessage,
} from '../../api'

const props = defineProps(['branch', 'role'])
const period = ref('2026-10'),
  usage = ref([]),
  error = ref(''),
  message = ref(''),
  busy = ref(false),
  meter = ref(''),
  date = ref('2026-10-31'),
  value = ref('')
const url = branchPath(props.branch)

const meters = computed(() => usage.value[1]?.meters || [])
const unit = computed(() => usage.value[1]?.unit || 'м³')
const resourceName = computed(() => resourceTitle(usage.value[1]?.resource_id))

async function load() {
  error.value = ''
  const previous = prevPeriod(period.value)
  const periods = previous ? [previous, period.value] : [period.value]
  const loaded = await Promise.all(
    periods.map((p) => api(url + '/calculation' + periodQuery(p))),
  )
  usage.value = loaded.length === 2 ? loaded : [loaded[0], loaded[0]]
  if (!meters.value.some((m) => m.meter_id === meter.value)) {
    meter.value = meters.value[0]?.meter_id || ''
  }
}

const fail = (e) =>
  (error.value = e.status === 404 ? noMetersMessage() : e.message)
onMounted(() => load().catch(fail))

async function save(file) {
  busy.value = true
  error.value = ''
  message.value = ''
  try {
    const r = file
      ? await api(url + '/readings/import', {
          method: 'POST',
          csv: true,
          body: await file.text(),
        })
      : await api(url + '/reading', {
          method: 'PUT',
          body: {
            meter_id: meter.value,
            reading_date: date.value,
            value: value.value,
          },
        })
    message.value =
      'Добавлено: ' +
      r.inserted +
      ' · Изменено: ' +
      r.updated +
      ' · Совпало: ' +
      r.unchanged
    await load()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <p v-if="error" role="alert">{{ error }}</p>
  <div class="panel">
    <div class="fields toolbar">
      <h2>{{ resourceName }}</h2>
      <label
        >Расчётный месяц<input
          type="month"
          v-model="period"
          @change="load().catch(fail)"
      /></label>
    </div>
    <table>
      <thead>
        <tr>
          <th>Месяц</th>
          <th>Расход</th>
          <th>Стоимость</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="u in usage" :key="u.period">
          <td>{{ u.period }}</td>
          <td>{{ number(u.quantity) }} {{ u.unit }}</td>
          <td>{{ money(u.cost_rub) }}</td>
        </tr>
      </tbody>
    </table>
    <details v-for="u in usage" :key="u.calculation_id">
      <summary>Приборы и тарифы · {{ u.period }}</summary>
      <div v-for="m in u.meters" :key="m.meter_id">
        <strong>{{ m.meter_id }}</strong>
        <p v-for="r in m.readings" :key="r.reading_date">
          {{ r.reading_date }} · {{ number(r.value) }} {{ u.unit }}
        </p>
        <p v-for="t in m.tariffs" :key="t.tariff_id">
          {{ money(t.rate_rub_per_unit) }}/{{ u.unit }} ·
          {{ t.consumer_category }} ·
          {{ t.includes_vat ? 'с НДС' : 'без НДС' }} ·
          <a
            v-if="isExternalUrl(t.source)"
            :href="t.source"
            target="_blank"
            rel="noopener noreferrer"
            >Источник</a
          >
          <span v-else>Источник: {{ t.source }}</span>
        </p>
        <p v-if="m.cost_status !== 'complete'">
          Статус расчёта: {{ m.coverage }} / {{ m.cost_status }}
        </p>
      </div>
    </details>
  </div>
  <form
    v-if="role === 'employee' && meters.length"
    class="panel"
    @submit.prevent="save()"
  >
    <h2>Показание прибора</h2>
    <p>{{ meter }} · повторный ввод на ту же дату исправит значение.</p>
    <div class="fields">
      <label v-if="meters.length > 1"
        >Прибор<select v-model="meter">
          <option v-for="m in meters" :key="m.meter_id" :value="m.meter_id">
            {{ m.meter_id }}
          </option>
        </select></label
      >
      <label>Дата замера<input type="date" v-model="date" required /></label
      ><label
        >Накопительное значение, {{ unit
        }}<input
          v-model="value"
          inputmode="decimal"
          placeholder="1268"
          required /></label
      ><Button type="submit" label="Сохранить" :disabled="busy" />
    </div>
    <label
      >Импорт CSV<input
        type="file"
        accept=".csv"
        :disabled="busy"
        @change="
          (e) => {
            if (e.target.files[0]) save(e.target.files[0])
            e.target.value = ''
          }
        "
    /></label>
    <p role="status">{{ message }}</p>
  </form>
</template>
