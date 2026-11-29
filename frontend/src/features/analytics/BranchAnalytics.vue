<script setup>
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import Button from 'primevue/button'
import {
  api,
  branchPath,
  periodQuery,
  prevPeriod,
  diffDecimal,
  compareDecimal,
  resourceTitle,
  money,
  number,
  noMetersMessage,
} from '../../api'

const props = defineProps(['branch', 'role', 'initialPeriod', 'resourceId'])
const emit = defineEmits(['works'])
const period = ref(props.initialPeriod || '2026-10'),
  cards = ref([]),
  series = ref([]),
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
const moneyStatusTitles = {
  incomplete_quantity: 'требуется уточнение показаний',
  tariff_boundary: 'нет единого тарифа за период',
  no_comparable_rate: 'нет единого тарифа за период',
  missing_tariff: 'нет тарифа за период',
}

const costDelta = computed(() => {
  if (
    series.value.length < 2 ||
    series.value.some((s) => s.cost_rub === null)
  ) {
    return null
  }
  return diffDecimal(series.value[1].cost_rub, series.value[0].cost_rub)
})

const tariffGrowthExplained = computed(() => {
  if (
    cards.value.some((c) => c.queue !== 'insufficient_data') ||
    series.value.length < 2
  )
    return false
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
  const previous = prevPeriod(period.value)
  const [alerts, prevCalc, currCalc] = await Promise.all([
    api(
      url + '/alerts' + periodQuery(period.value, props.resourceId || 'water')
    ),
    api(
      url +
        '/calculation' +
        periodQuery(previous || period.value, props.resourceId || 'water')
    ),
    api(
      url +
        '/calculation' +
        periodQuery(period.value, props.resourceId || 'water')
    ),
  ])
  cards.value = alerts
  series.value = [prevCalc, currCalc]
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
  const question = text.trim()
  try {
    recommendation.value = await api(
      url + '/alerts/recommendation' + periodQuery(card.period, card.resource_id),
      {
        method: 'POST',
        body: question ? { question } : {},
        signal: request.signal,
      }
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
  <div v-if="loaded" class="panel">
    <div class="fields toolbar">
      <h2>
        {{ resourceTitle(series[1]?.resource_id) }} · {{ series[1]?.period }}
      </h2>
    </div>
    <div class="metrics">
      <div>
        <small>Расход за период</small
        ><strong>{{ number(series[1].quantity) }} {{ series[1].unit }}</strong>
      </div>
      <div>
        <small>Изменение платы к {{ series[0].period }}</small
        ><strong>{{
          costDelta !== null ? money(costDelta) : 'Нет точной суммы'
        }}</strong>
      </div>
    </div>
    <p v-if="tariffGrowthExplained" class="notice">
      Расход снизился с {{ number(series[0].quantity) }} до
      {{ number(series[1].quantity) }} {{ series[1].unit }}. Рост платы
      объясняется увеличением тарифа в периоде {{ series[1].period }}.
    </p>
    <p v-if="!cards.length">Запрос проверки по этому периоду не требуется.</p>
  </div>
  <article v-for="card in cards" :key="card.alert_id" class="panel">
    <small :class="['status', { 'status-warning': card.queue === 'check_consumption' }]">
      {{ queueTitles[card.queue] || card.queue }}
    </small>
    <h2>{{ card.recommendation }}</h2>
    <template v-if="card.queue !== 'insufficient_data'">
      <p v-if="card.priority_rub !== null">
        Денежный приоритет <b>{{ money(card.priority_rub) }}</b>
      </p>
      <p v-else>
        Денежный приоритет:
        <b>{{
          moneyStatusTitles[card.money_status] ||
          moneyStatusTitles.incomplete_quantity
        }}</b>
      </p>
    </template>
    <table v-if="card.signals.length">
      <thead>
        <tr>
          <th>Основание</th>
          <th>Ориентир</th>
          <th>Отклонение</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="s in card.signals" :key="s.basis">
          <td>
            {{
              s.basis === 'own_history'
                ? 'Собственная история'
                : 'Похожие отделения'
            }}
          </td>
          <td>{{ number(s.expected_quantity) }} {{ card.unit }}</td>
          <td>{{ money(s.excess_cost_rub) }}</td>
        </tr>
      </tbody>
    </table>
    <p v-if="card.possible_effect" class="notice">
      Возможный эффект: {{ money(card.possible_effect.rub_per_month) }} за
      месяц. {{ card.possible_effect.assumption }}
    </p>
    <Button
      v-if="role === 'regional_manager' && card.queue === 'check_consumption'"
      label="Запросить проверку"
      :disabled="busy"
      @click="request(card)"
    />
    <section
      v-if="role === 'regional_manager'"
      class="recommendation"
      aria-label="Рекомендация по карточке"
    >
      <Button
        type="button"
        label="Получить рекомендацию"
        severity="secondary"
        outlined
        :disabled="recommending"
        @click="recommend(card)"
      />
      <form class="question" @submit.prevent="recommend(card, question)">
        <label>
          Уточняющий вопрос
          <input v-model="question" type="text" maxlength="500" required />
        </label>
        <Button
          type="submit"
          label="Задать вопрос"
          severity="secondary"
          outlined
          :disabled="recommending || !question.trim()"
        />
      </form>
      <p v-if="recommendationError" role="alert">{{ recommendationError }}</p>
      <div role="status">
        <p v-if="recommending">Получаю ответ…</p>
        <template v-else-if="recommendation">
          <small v-if="recommendation.source === 'llm'">Ответ DeepSeek</small>
          <p v-else>Сейчас доступна рекомендация по правилам.</p>
          <p
            v-if="
              recommendation.source === 'llm' ||
              recommendation.answer !== card.recommendation
            "
            class="recommendation-answer"
          >
            {{ recommendation.answer }}
          </p>
        </template>
      </div>
    </section>
  </article>
</template>

<style scoped>
.recommendation {
  border-top: 1px solid #e3e9e2;
  margin-top: 16px;
  padding-top: 12px;
}
.question {
  display: flex;
  align-items: end;
  flex-wrap: wrap;
  gap: 0 12px;
  margin-bottom: 12px;
}
.question label {
  flex: 1 1 18rem;
  margin: 0 0 8px;
}
.recommendation-answer {
  margin-top: 6px;
  overflow-wrap: anywhere;
  white-space: pre-line;
}
</style>
