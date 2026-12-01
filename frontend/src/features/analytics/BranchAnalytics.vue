<script setup>
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Tag from 'primevue/tag'
import { useToast } from 'primevue/usetoast'
import {
  api,
  branchPath,
  clarificationForCalculation,
  periodQuery,
  prevPeriod,
  shiftPeriod,
  diffDecimal,
  compareDecimal,
  resourceTitle,
  money,
  number,
  formatTextNumbers,
  unitLabel,
  noMetersMessage,
} from '../../api'
import SignalComparisonChart from '../../components/charts/SignalComparisonChart.vue'
import MonthlyTrendChart from '../../components/charts/MonthlyTrendChart.vue'
import { renderAnswer } from './assistantMarkdown.js'

const props = defineProps(['branch', 'role', 'initialPeriod', 'resourceId'])
const canRequest = computed(() => ['regional_manager', 'city_manager'].includes(props.role))
const canClarify = computed(() => ['regional_manager', 'city_manager', 'branch_manager'].includes(props.role))
const emit = defineEmits(['works'])
const toast = useToast()
const period = ref(props.initialPeriod || '2026-10'),
  cards = ref([]),
  series = ref([]),
  history = ref([]),
  clarifications = ref([]),
  clarifyPrompt = ref(''),
  clarifyOpenFor = ref(''),
  error = ref(''),
  loaded = ref(false),
  busy = ref(false)
const question = ref('')
const recommendation = ref(null)
const recommendationError = ref('')
const recommending = ref(false)
let recommendationRequest
const url = branchPath(props.branch)

const queueTitles = {
  check_consumption: 'Проверить потребление',
  clarify_data: 'Уточнить данные',
  insufficient_data: 'Недостаточно данных',
}
const queueSeverities = {
  check_consumption: 'warn',
  clarify_data: 'info',
  insufficient_data: 'secondary',
}
const moneyStatusTitles = {
  incomplete_quantity: 'требуется уточнение показаний',
  tariff_boundary: 'нет единого тарифа за период',
  no_comparable_rate: 'нет единого тарифа за период',
  missing_tariff: 'нет тарифа за период',
}

const costDelta = computed(() => {
  if (series.value.length < 2 || series.value.some((s) => s.cost_rub === null)) {
    return null
  }
  return diffDecimal(series.value[1].cost_rub, series.value[0].cost_rub)
})

const tariffGrowthExplained = computed(() => {
  if (cards.value.some((c) => c.queue !== 'insufficient_data') || series.value.length < 2) {
    return false
  }
  const [prev, curr] = series.value
  if (
    prev.quantity === null ||
    curr.quantity === null ||
    prev.cost_rub === null ||
    curr.cost_rub === null
  ) {
    return false
  }
  if (
    compareDecimal(curr.quantity, prev.quantity) > 0 ||
    compareDecimal(curr.cost_rub, prev.cost_rub) <= 0
  ) {
    return false
  }
  const prevRate = prev.meters[0]?.tariffs[0]?.rate_rub_per_unit
  const currRate = curr.meters[0]?.tariffs[0]?.rate_rub_per_unit
  return Boolean(prevRate && currRate && compareDecimal(currRate, prevRate) > 0)
})

async function load() {
  error.value = ''
  loaded.value = false
  const resId = props.resourceId || 'water'
  const previous = prevPeriod(period.value)
  const fromPeriod = shiftPeriod(period.value, -5) || previous || period.value
  const [alerts, prevCalc, currCalc, histRows, clarifyRows] = await Promise.all([
    api(url + '/alerts' + periodQuery(period.value, resId)),
    api(url + '/calculation' + periodQuery(previous || period.value, resId)),
    api(url + '/calculation' + periodQuery(period.value, resId)),
    api(
      url +
        '/usage?resource_id=' +
        encodeURIComponent(resId) +
        '&from=' +
        encodeURIComponent(fromPeriod) +
        '&to=' +
        encodeURIComponent(period.value),
    ).catch(() => []),
    api(url + '/clarifications').catch(() => []),
  ])
  cards.value = alerts
  series.value = [prevCalc, currCalc]
  history.value = Array.isArray(histRows) ? histRows : []
  clarifications.value = Array.isArray(clarifyRows) ? clarifyRows : []
  loaded.value = true
}

const fail = (e) =>
  (error.value =
    e.status === 404 ? noMetersMessage(props.resourceId || 'water') : e.message)
onMounted(() => load().catch(fail))
onBeforeUnmount(() => recommendationRequest?.abort())

async function recommend(card, text = '') {
  if (recommending.value) return
  const request = new AbortController()
  recommendationRequest = request
  recommendationError.value = ''
  recommending.value = true
  const q = text.trim()
  try {
    recommendation.value = await api(
      url + '/alerts/recommendation' + periodQuery(card.period, card.resource_id),
      {
        method: 'POST',
        body: q ? { question: q } : {},
        signal: request.signal,
      },
    )
  } catch (e) {
    if (!request.signal.aborted) {
      recommendation.value = null
      recommendationError.value = e.message
    }
  } finally {
    recommendationRequest = null
    recommending.value = false
  }
}

const clarificationTitles = {
  open: 'Запрос сверки отправлен сотрудникам объекта',
  confirmed_zero: 'Сотрудник объекта подтвердил нулевой расход',
  confirmed_context: 'Сотрудник объекта пояснил причину изменения',
  reading_updated: 'Показания обновлены сотрудником объекта',
  escalated: 'Сотрудник объекта передал задачу в службу эксплуатации',
}

function cardClarification(card) {
  return clarificationForCalculation(clarifications.value, card)
}

async function requestClarification(card) {
  busy.value = true
  error.value = ''
  try {
    const saved = await api(url + '/clarifications', {
      method: 'POST',
      body: {
        resource_id: card.resource_id,
        period: card.period,
        prompt: clarifyPrompt.value.trim(),
      },
    })
    clarifyOpenFor.value = ''
    clarifyPrompt.value = ''
    clarifications.value = [
      saved,
      ...clarifications.value.filter((c) => c.clarification_id !== saved.clarification_id),
    ]
    toast.add({
      severity: 'info',
      summary: 'Запрос сверки отправлен сотрудникам объекта',
      detail: 'Задача появилась у сотрудника и руководителя объекта без вызова службы эксплуатации.',
      life: 3200,
    })
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function request(card) {
  busy.value = true
  error.value = ''
  try {
    await api(url + '/works', {
      method: 'POST',
      body: {
        alert_id: card.alert_id,
        period: card.period,
        resource_id: card.resource_id,
      },
    })
    toast.add({
      severity: 'success',
      summary: 'Заявка на проверку создана',
      detail: 'Переходим в раздел эксплуатации.',
      life: 3200,
    })
    emit('works', props.branch)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
  <div v-if="loaded" class="branch-analytics">
    <div class="summary-block">
      <div class="toolbar">
        <h2>{{ resourceTitle(series[1]?.resource_id) }} · {{ series[1]?.period }}</h2>
      </div>
      <div class="kpi-grid">
        <div class="kpi-card">
          <small>Расход за период</small>
          <strong>{{ number(series[1].quantity) }} {{ unitLabel(series[1].unit, props.resourceId) }}</strong>
        </div>
        <div class="kpi-card">
          <small>Стоимость за период</small>
          <strong>{{ series[1].cost_rub !== null ? money(series[1].cost_rub) : 'Нет точной суммы' }}</strong>
        </div>
        <div
          class="kpi-card"
          :class="{ 'kpi-warning': costDelta !== null && Number(costDelta) > 0, 'kpi-success': costDelta !== null && Number(costDelta) <= 0 }"
        >
          <small>Изменение платы к {{ series[0].period }}</small>
          <strong>{{ costDelta !== null ? money(costDelta) : 'Нет точной суммы' }}</strong>
        </div>
      </div>

      <p v-if="tariffGrowthExplained" class="notice notice-info">
        Расход снизился с {{ number(series[0].quantity) }} до
        {{ number(series[1].quantity) }} {{ unitLabel(series[1].unit, props.resourceId) }}. Рост платы
        объясняется увеличением тарифа в периоде {{ series[1].period }}.
      </p>

      <MonthlyTrendChart
        v-if="history.length >= 2"
        :items="history"
        :active-period="series[1]?.period"
        :unit="unitLabel(series[1]?.unit, props.resourceId)"
      />

      <p v-if="!cards.length" class="muted">Запрос проверки по этому периоду не требуется.</p>
    </div>

    <article v-for="card in cards" :key="card.alert_id" class="alert-card">
      <Tag
        :value="queueTitles[card.queue] || card.queue"
        :severity="queueSeverities[card.queue] || 'info'"
        class="alert-tag"
      />
      <h3>{{ card.recommendation }}</h3>

      <template v-if="card.queue !== 'insufficient_data'">
        <p v-if="card.priority_rub !== null" class="priority-line">
          Приоритет проверки: <b>{{ money(card.priority_rub) }}</b>
        </p>
        <p v-if="card.priority_rub !== null" class="muted">
          Минимум по доступным основаниям ниже. Это другая оценка, чем превышение сетевого демо-ориентира.
        </p>
        <p v-else class="priority-line">
          Денежный приоритет:
          <b>{{ moneyStatusTitles[card.money_status] || moneyStatusTitles.incomplete_quantity }}</b>
        </p>
      </template>

      <SignalComparisonChart
        v-if="card.signals.length || series.length === 2"
        :unit="unitLabel(card.unit || series[1]?.unit, props.resourceId)"
        :actual-label="`Факт (${series[1]?.period})`"
        :actual-quantity="card.actual_quantity ?? series[1]?.quantity"
        :previous-label="`Прошлый месяц (${series[0]?.period})`"
        :previous-quantity="series[0]?.quantity"
        :signals="card.signals"
      />

      <div v-if="card.signals.length" class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Основание</th>
              <th>Ориентир</th>
              <th>Отклонение</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in card.signals" :key="s.basis">
              <td>{{ s.basis === 'own_history' ? 'Собственная история' : 'Похожие объекты' }}</td>
              <td>{{ number(s.expected_quantity) }} {{ unitLabel(card.unit, props.resourceId) }}</td>
              <td>{{ money(s.excess_cost_rub) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <p v-if="card.possible_effect" class="notice">
        Условная оценка возможного эффекта: <b>{{ money(card.possible_effect.rub_per_month) }}</b> за месяц.
        {{ formatTextNumbers(card.possible_effect.assumption) }}
      </p>

      <div v-if="card.context_notes?.length" class="context-notes">
        <p v-for="(note, nIdx) in card.context_notes" :key="`${note.kind}:${nIdx}`" class="notice notice-info">
          <b>{{ note.title }}</b><template v-if="note.date"> ({{ note.date }})</template><template v-if="note.detail">: {{ note.detail }}</template>
        </p>
      </div>

      <p v-if="cardClarification(card)" class="notice notice-info">
        <b>{{ clarificationTitles[cardClarification(card).status] || cardClarification(card).status }}</b>
        <template v-if="cardClarification(card).resolution_note">: {{ cardClarification(card).resolution_note }}</template>
      </p>

      <div class="alert-actions">
        <Button
          v-if="canRequest && card.queue === 'check_consumption'"
          label="Запросить проверку"
          :disabled="busy"
          @click="request(card)"
        />
        <Button
          v-if="canClarify && (card.queue === 'clarify_data' || (canRequest && card.queue === 'check_consumption'))"
          :label="card.queue === 'clarify_data' ? 'Запросить сверку на объекте' : 'Уточнить у сотрудника объекта'"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="clarifyOpenFor = clarifyOpenFor === card.alert_id ? '' : card.alert_id"
        />
      </div>

      <form
        v-if="canClarify && clarifyOpenFor === card.alert_id"
        class="clarify-prompt-form"
        @submit.prevent="requestClarification(card)"
      >
        <label>
          Что уточнить у сотрудника/руководителя объекта (необязательно)
          <InputText
            v-model="clarifyPrompt"
            maxlength="500"
            :placeholder="card.queue === 'clarify_data' ? 'Например: сверьте показание или подтвердите простой' : 'Например: уточните, был ли ремонт или новые помещения'"
          />
        </label>
        <div class="clarify-prompt-actions">
          <Button type="submit" label="Отправить сотрудникам объекта" size="small" :disabled="busy" />
          <Button type="button" label="Отмена" size="small" severity="secondary" text @click="clarifyOpenFor = ''" />
        </div>
      </form>

      <section
        v-if="canRequest"
        class="recommendation"
        aria-label="Рекомендация по карточке"
      >
        <Button
          type="button"
          label="Получить рекомендацию"
          severity="secondary"
          outlined
          size="small"
          :disabled="recommending"
          @click="recommend(card)"
        />
        <form class="question" @submit.prevent="recommend(card, question)">
          <label>
            Уточняющий вопрос
            <InputText v-model="question" maxlength="500" placeholder="Уточните причину или действие…" required />
          </label>
          <Button
            type="submit"
            label="Задать вопрос"
            severity="secondary"
            outlined
            size="small"
            :disabled="recommending || !question.trim()"
          />
        </form>
        <p v-if="recommendationError" class="notice notice-error" role="alert">{{ recommendationError }}</p>
        <div role="status">
          <p v-if="recommending" class="muted">Получаю ответ…</p>
          <template v-else-if="recommendation">
            <small v-if="recommendation.source === 'llm'">Ответ DeepSeek</small>
            <p v-else class="muted">Сейчас доступна рекомендация по правилам.</p>
            <div
              v-if="recommendation.source === 'llm'"
              class="recommendation-answer recommendation-markdown"
              v-html="renderAnswer(recommendation.answer)"
            ></div>
            <p v-else-if="recommendation.answer !== card.recommendation" class="recommendation-answer">
              {{ recommendation.answer }}
            </p>
          </template>
        </div>
      </section>
    </article>
  </div>
</template>

<style scoped>
.branch-analytics {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  min-width: 0;
  gap: 16px;
}
.alert-card {
  padding: 18px;
  border: 1px solid var(--stroke);
  border-radius: 16px;
  background: var(--surface);
}
.alert-tag {
  margin-bottom: 10px;
}
.alert-card h3 {
  margin: 0 0 8px;
  font-size: 17px;
}
.priority-line {
  font-size: 14px;
  margin-bottom: 10px;
}
.alert-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}
.context-notes {
  display: grid;
  gap: 8px;
  margin-top: 10px;
}
.clarify-prompt-form {
  display: grid;
  gap: 8px;
  margin-top: 10px;
  padding: 12px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
}
.clarify-prompt-form label {
  margin: 0;
}
.clarify-prompt-form :deep(input) {
  width: 100%;
}
.clarify-prompt-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.recommendation {
  border-top: 1px solid var(--stroke);
  margin-top: 16px;
  padding-top: 14px;
}
.question {
  display: flex;
  align-items: flex-end;
  flex-wrap: wrap;
  gap: 8px 12px;
  margin: 10px 0;
}
.question label {
  flex: 1 1 16rem;
  margin: 0;
}
.question :deep(input) {
  width: 100%;
}
.recommendation-answer {
  margin-top: 8px;
  padding: 12px;
  border-radius: 10px;
  background: var(--blue-soft);
  overflow-wrap: anywhere;
  white-space: pre-line;
}
.recommendation-markdown {
  white-space: normal;
  line-height: 1.6;
}
.recommendation-markdown :deep(> :first-child) {
  margin-top: 0;
}
.recommendation-markdown :deep(> :last-child) {
  margin-bottom: 0;
}
.recommendation-markdown :deep(h1),
.recommendation-markdown :deep(h2),
.recommendation-markdown :deep(h3) {
  font-size: 1.05em;
  margin: 14px 0 6px;
}
.recommendation-markdown :deep(ul),
.recommendation-markdown :deep(ol) {
  padding-left: 1.5rem;
}
.recommendation-markdown :deep(pre) {
  display: block;
  max-width: 100%;
  overflow-x: auto;
}
.recommendation-markdown :deep(table) {
  border-collapse: collapse;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.recommendation-markdown :deep(th) {
  background: var(--surface);
  font-weight: 650;
}
.recommendation-markdown :deep(th),
.recommendation-markdown :deep(td) {
  padding: 6px 10px;
  border: 1px solid var(--stroke);
  text-align: left;
  vertical-align: top;
}
.recommendation-markdown :deep(pre) {
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--stroke);
  background: var(--surface);
  font-size: 12.5px;
}
.recommendation-markdown :deep(blockquote) {
  margin: 8px 0;
  padding: 6px 10px;
  border-left: 3px solid var(--accent);
  background: var(--surface);
  border-radius: 0 8px 8px 0;
  color: var(--muted);
}
</style>
