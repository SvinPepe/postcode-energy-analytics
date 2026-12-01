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

const props = defineProps(['branch', 'role', 'initialPeriod', 'resourceId', 'overrunBasis'])
const canRequest = computed(() => ['regional_manager', 'city_manager'].includes(props.role))
const canClarify = computed(() => ['regional_manager', 'city_manager', 'branch_manager'].includes(props.role))
const emit = defineEmits(['works'])
const toast = useToast()
const period = ref(props.initialPeriod || '2026-10'),
  cards = ref([]),
  series = ref([]),
  history = ref([]),
  efficiency = ref(null),
  efficiencyUnavailable = ref(false),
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
const efficiencyStatuses = {
  missing_usage: 'За выбранный месяц нет рассчитанного расхода.',
  insufficient_baseline: 'Недостаточно данных для оценки по истории объекта.',
  incomplete_current_data: 'Для оценки нужны полные показания и данные об условиях работы за месяц.',
  unconfirmed_zero: 'Требуется сверка нулевого расхода.',
  confirmed_zero: 'Нулевой расход подтверждён. Для этого месяца индекс не рассчитывается.',
  zero_baseline: 'По имеющейся истории ожидаемый расход слишком мал для сравнения.',
  unstable_baseline: 'Расход по истории объекта пока нельзя оценить надёжно.',
  extrapolated: 'Условия этого месяца выходят за пределы данных базового года.',
}
const efficiencyFactors = {
  days: 'дни в месяце',
  open_hours: 'часы работы',
  visitors: 'посещаемость',
  hdd18: 'потребность в отоплении',
  cdd22: 'потребность в охлаждении',
}
const comparisonBases = {
  own_history: {
    title: 'Прошлые месяцы объекта',
    description: 'Медиана сопоставимых прошлых месяцев. Для сезонного расхода берётся тот же месяц прошлых лет.',
  },
  similar_branches: {
    title: 'Похожие объекты',
    description: 'Медиана расхода за тот же месяц у аналогов с поправкой на площадь.',
  },
}
const overrun = computed(() => cards.value[0])
const overrunTariff = computed(() => {
  const current = series.value[1]
  if (overrun.value?.priority_rub == null || overrun.value.calculation_id !== current?.calculation_id) return null
  // A published amount is based on one common tariff across all contributing meters.
  return current.meters[0]?.tariffs[0]?.rate_rub_per_unit ?? null
})
const modeledOverrun = computed(() => {
  const estimate = efficiency.value?.modeled_overrun
  if (props.overrunBasis === 'comparison' || !estimate ||
    estimate.calculation_id !== series.value[1]?.calculation_id) return null
  return estimate
})
const historicalDelta = computed(() => {
  const estimate = efficiency.value
  if (estimate?.index == null || estimate.quantity == null || estimate.expected_quantity == null) return null
  return {
    quantity: diffDecimal(estimate.quantity, estimate.expected_quantity),
    percent: diffDecimal(estimate.index, '100'),
  }
})

function signedValue(value) {
  return (Number(value) > 0 ? '+' : '') + number(value)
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
  const [alerts, prevCalc, currCalc, histRows, clarifyRows, baseline] = await Promise.all([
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
    api(url + '/efficiency' + periodQuery(period.value, resId)).catch(() => null),
  ])
  cards.value = alerts
  series.value = [prevCalc, currCalc]
  history.value = Array.isArray(histRows) ? histRows : []
  clarifications.value = Array.isArray(clarifyRows) ? clarifyRows : []
  efficiency.value = baseline
  efficiencyUnavailable.value = !baseline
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

      <section class="overrun-calculation" aria-label="Как посчитан перерасход">
        <h3>Как посчитан перерасход</h3>
        <template v-if="modeledOverrun">
          <p class="overrun-total">Оценка по ресурсу <strong>{{ money(modeledOverrun.excess_cost_rub) }}</strong></p>
          <div class="overrun-basis">
            <h4>С учётом погоды и режима работы</h4>
            <dl class="calculation-values">
              <div>
                <dt>Фактический расход</dt>
                <dd>{{ number(efficiency.quantity, 6) }} кВт·ч</dd>
              </div>
              <div>
                <dt>Ожидаемый расход</dt>
                <dd :title="efficiency.expected_quantity">{{ number(efficiency.expected_quantity, 3) }} кВт·ч</dd>
              </div>
              <div>
                <dt>Расход сверх ожидаемого</dt>
                <dd :title="modeledOverrun.excess_quantity">{{ number(modeledOverrun.excess_quantity, 3) }} кВт·ч</dd>
              </div>
              <div>
                <dt>Средняя цена за месяц</dt>
                <dd :title="modeledOverrun.average_price_rub_per_unit">{{ number(modeledOverrun.average_price_rub_per_unit, 2) }} ₽/кВт·ч</dd>
              </div>
            </dl>
            <p class="muted">Умножаем расход сверх ожидаемого на среднюю цену. Средняя цена — стоимость всего расхода за месяц, делённая на его объём.</p>
          </div>
        </template>
        <p v-else-if="overrunBasis === 'modeled'" class="muted">Не удалось сверить оценку с текущим расчётом. Обновите сводку и снова откройте разбор.</p>
        <template v-else-if="overrun?.signals.length">
          <p v-if="overrun.priority_rub !== null" class="overrun-total">
            Оценка по ресурсу <strong>{{ money(overrun.priority_rub) }}</strong>
          </p>
          <p class="muted">
            Факт {{ number(overrun.actual_quantity, 6) }} {{ unitLabel(overrun.unit, props.resourceId) }}
            <template v-if="overrunTariff !== null">
              · единый тариф {{ number(overrunTariff, 6) }} ₽/{{ unitLabel(overrun.unit, props.resourceId) }}
            </template>
          </p>
          <div v-for="signal in overrun.signals" :key="signal.basis" class="overrun-basis">
            <h4>{{ comparisonBases[signal.basis]?.title }}</h4>
            <small>{{ comparisonBases[signal.basis]?.description }}</small>
            <dl class="calculation-values">
              <div>
                <dt>Ориентир</dt>
                <dd>{{ number(signal.expected_quantity, 6) }} {{ unitLabel(overrun.unit, props.resourceId) }}</dd>
              </div>
              <div>
                <dt>Факт минус ориентир</dt>
                <dd>+{{ number(signal.excess_quantity, 6) }} {{ unitLabel(overrun.unit, props.resourceId) }}</dd>
              </div>
              <div v-if="signal.excess_cost_rub !== null">
                <dt>Разница × тариф</dt>
                <dd>{{ money(signal.excess_cost_rub) }}</dd>
              </div>
            </dl>
          </div>
          <p v-if="overrun.priority_rub === null" class="muted">Оценка в рублях недоступна: {{ moneyStatusTitles[overrun.money_status] || moneyStatusTitles.incomplete_quantity }}.</p>
          <p v-else-if="overrunTariff === null" class="muted">Тариф в текущем расчёте не совпал с версией оценки. Обновите разбор.</p>
          <p v-if="overrun.priority_rub !== null && overrun.signals.length > 1" class="muted">В сумму по объекту входит меньшая из этих оценок.</p>
        </template>
        <p v-else-if="!overrun" class="muted">Расход в пределах доступных ориентиров.</p>
        <p v-else-if="overrun.queue === 'clarify_data'" class="muted">Сначала требуется сверить показания.</p>
        <p v-else class="muted">Недостаточно данных для оценки перерасхода.</p>
      </section>

      <section class="history-baseline" aria-label="Расход относительно своей истории">
        <h3>Расход относительно своей истории</h3>
        <p v-if="efficiencyUnavailable" class="muted">Не удалось загрузить оценку по истории.</p>
        <template v-else-if="efficiency">
          <dl class="calculation-values">
            <div v-if="efficiency.quantity !== null">
              <dt>Фактический расход</dt>
              <dd>{{ number(efficiency.quantity, 6) }} {{ unitLabel(efficiency.unit, efficiency.resource_id) }}</dd>
            </div>
            <div v-if="efficiency.expected_quantity !== null">
              <dt>Ожидаемый расход</dt>
              <dd>{{ number(efficiency.expected_quantity) }} {{ unitLabel(efficiency.unit, efficiency.resource_id) }}</dd>
            </div>
            <div v-if="efficiency.index !== null">
              <dt>Индекс к своей истории</dt>
              <dd>{{ number(efficiency.index) }}</dd>
            </div>
            <div v-if="historicalDelta">
              <dt>Отличие от ожидаемого</dt>
              <dd>{{ signedValue(historicalDelta.quantity) }} {{ unitLabel(efficiency.unit, efficiency.resource_id) }} ({{ signedValue(historicalDelta.percent) }}%)</dd>
            </div>
          </dl>
          <p v-if="efficiency.index !== null" class="muted">
            База за {{ efficiency.baseline_year }} год. Учтены {{ efficiency.factors.map(factor => efficiencyFactors[factor] || factor).join(', ') }}.
            Индекс 100 означает совпадение с ожидаемым расходом по этой базе.
            <template v-if="efficiency.heating_balance_c !== null">
              Расчётная температура начала отопления — {{ number(efficiency.heating_balance_c) }} °C.
            </template>
          </p>
          <p v-else class="muted">{{ efficiencyStatuses[efficiency.status] }}</p>
        </template>
      </section>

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

      <SignalComparisonChart
        v-if="card.signals.length || series.length === 2"
        :unit="unitLabel(card.unit || series[1]?.unit, props.resourceId)"
        :actual-label="`Факт (${series[1]?.period})`"
        :actual-quantity="card.actual_quantity ?? series[1]?.quantity"
        :previous-label="`Прошлый месяц (${series[0]?.period})`"
        :previous-quantity="series[0]?.quantity"
        :signals="card.signals"
      />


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
.history-baseline, .overrun-calculation {
  margin: 14px 0;
  padding: 14px 16px;
  border: 1px solid var(--stroke);
  border-radius: var(--radius-control);
  background: var(--surface-soft);
}
.history-baseline h3, .overrun-calculation h3 { margin: 0 0 8px; }
.history-baseline p, .overrun-calculation p { margin: 8px 0 0; }
.overrun-total strong { color: var(--accent); margin-inline-start: 4px; }
.overrun-basis {
  padding: 10px 0 0;
  margin-top: 10px;
  border-top: 1px solid var(--stroke);
}
.overrun-basis h4 { margin: 0; font-size: 14px; }
.overrun-basis small { margin: 2px 0 8px; }
.calculation-values {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 24px;
  margin: 0;
}
.calculation-values dt { color: var(--muted); font-size: 13px; }
.calculation-values dd { margin: 2px 0 0; font-size: 16px; font-weight: 650; }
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
