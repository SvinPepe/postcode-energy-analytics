<script setup>
import { ref } from 'vue'
import Button from 'primevue/button'
import { api, formatTextNumbers, money, number, unitLabel } from '../../api'
import SourceList from './SourceList.vue'
const props = defineProps([
  'sources',
  'branches',
  'branch',
  'catalog',
  'pending',
])
const emit = defineEmits(['work', 'open'])
const applying = ref(''),
  errors = ref({}),
  applied = ref({}),
  journal = ref([])
const statuses = {
  requested: 'Ожидает назначения',
  assigned: 'Назначена',
  in_progress: 'В работе',
  completed: 'Завершена',
  cancelled: 'Отменена',
}
const fields = {
  title: 'Название',
  work_type: 'Вид работы',
  due_date: 'Срок',
  assignee: 'Исполнитель',
  contractor_id: 'Подрядчик',
  from_status: 'Исходный статус',
  status: 'Новый статус',
  result: 'Результат',
}
const branchName = (id) =>
  props.branches.find((b) => b.branch_id === id)?.name || id
const kind = (id) =>
  props.catalog?.work_types?.find((k) => k.id === id)?.name ||
  'Проверка расхода'
const resourceName = (id) =>
  props.catalog?.resources?.find((r) => r.resource_id === id)?.name || 'Ресурс'
const networkParts = (s) => s.data.resources || [s]
function sourceContext(source) {
  const c = source.context
  if (!c) return ''
  let period = c.period
  if (/^\d{4}-(0[1-9]|1[0-2])$/.test(period || '')) {
    period = new Intl.DateTimeFormat('ru-RU', {
      month: 'long', year: 'numeric', timeZone: 'UTC',
    }).format(new Date(c.period + '-01T00:00:00Z'))
  }
  return [period, c.resource_id && resourceName(c.resource_id), c.branch_id && branchName(c.branch_id)]
    .filter(Boolean).join(' — ')
}
function value(key, val) {
  return key === 'work_type'
    ? kind(val)
    : key === 'status' || key === 'from_status'
      ? statuses[val] || val
      : val
}
async function confirm(action) {
  applying.value = action.action_id
  errors.value[action.action_id] = ''
  try {
    applied.value[action.action_id] = await api(
      '/assistant/actions/' + encodeURIComponent(action.action_id) + '/confirm',
      { method: 'POST' },
    )
    window.dispatchEvent(new Event('energy:works-changed'))
  } catch (e) {
    errors.value[action.action_id] = e.message
  } finally {
    applying.value = ''
  }
}
async function loadJournal() {
  try {
    journal.value = await api('/assistant/actions')
  } catch (e) {
    errors.value.journal = e.message
  }
}
const actions = () =>
  [
    ...props.sources
      .filter((s) => s.id.startsWith('prepare_') && s.data?.action_id)
      .map((s) => s.data),
    ...journal.value,
  ].filter(
    (a, i, all) => all.findIndex((v) => v.action_id === a.action_id) === i,
  )
</script>
<template>
  <div class="assistant-sources">
    <template v-for="(s, i) in sources" :key="s.key || s.id + i">
      <details v-if="!s.id.startsWith('prepare_')">
        <summary>
          {{ s.title }}
          <span v-if="sourceContext(s)" class="source-context">{{ sourceContext(s) }}</span>
        </summary>
        <template v-if="s.id === 'calculation'">
          <p v-if="s.data.status === 'unavailable'">{{ s.data.reason }}</p>
          <template v-else
            ><p>
              Расход: {{ number(s.data.quantity) }} {{ unitLabel(s.data.unit, s.context?.resource_id) }}.
              Стоимость: {{ s.data.cost_rub == null ? 'нет данных' : money(s.data.cost_rub) }}.
            </p>
            <p
              v-if="
                s.data.coverage !== 'complete' ||
                s.data.cost_status !== 'complete'
              "
            >
              Расчёт неполный. Проверьте показания и тарифы.
            </p>
            <button
              type="button"
              class="quiet-button"
              @click="emit('open', 'Учёт', s.context?.branch_id, s.context)"
            >
              Открыть учёт
            </button>
            <details>
              <summary>Показания и тарифы</summary>
              <div v-for="m in s.data.meters" :key="m.meter_id">
                <p v-for="r in m.readings" :key="r.reading_date">
                  {{ r.reading_date }}: {{ number(r.value) }} {{ unitLabel(s.data.unit, s.context?.resource_id) }}
                </p>
                <p v-for="t in m.tariffs" :key="t.tariff_id">
                  Тариф: {{ number(t.rate_rub_per_unit) }} ₽/{{ unitLabel(s.data.unit, s.context?.resource_id) }},
                  {{ t.valid_from }} — {{ t.valid_until }}. {{ t.source }}
                </p>
              </div>
            </details></template
          >
        </template>
        <template v-else-if="s.id === 'alerts'"
          ><p v-if="!s.data.length">Нет отклонений по выбранным данным.</p>
          <div v-for="a in s.data" :key="a.alert_id">
            <p>{{ formatTextNumbers(a.recommendation) }}</p>
            <p v-for="signal in a.signals" :key="signal.basis">
              {{
                ['history','own_history'].includes(signal.basis)
                  ? 'Собственная история'
                  : ['peers','similar_branches'].includes(signal.basis)
                    ? 'Похожие отделения'
                    : signal.basis
              }}: ориентир {{ number(signal.expected_quantity) }} {{ unitLabel(a.unit, a.resource_id) }},
              превышение {{ number(signal.excess_quantity) }} {{ unitLabel(a.unit, a.resource_id) }},
              стоимость превышения {{ money(signal.excess_cost_rub) }}.
            </p>
          </div></template
        >
        <template v-else-if="s.id === 'works'"
          ><p>
            {{ branchName(s.data.branch_id || branch) }}. Всего:
            {{ s.data.total }}. {{ s.data.scope }}
          </p>
          <p v-for="w in s.data.items" :key="w.work_id">
            <button
              type="button"
              class="quiet-button work-link"
              @click="
                emit('work', {
                  branch_id: s.data.branch_id || branch,
                  work_id: w.work_id,
                })
              "
            >
              {{ s.display?.[w.work_id] || kind(w.work_type) }}</button
            ><span
              >{{ statuses[w.status] }}, {{ w.due_date || 'без срока' }}</span
            >
          </p>
          <p v-if="s.data.truncated">
            Показаны первые 40 работ. Полный список в эксплуатации.
          </p></template
        >
        <template v-else-if="s.id === 'branches'"
          ><SourceList :items="s.data" v-slot="{ item: b }"><p>{{ b.name }}</p></SourceList></template
        >
        <template v-else-if="s.id === 'network'"
          ><section v-for="(part, n) in networkParts(s)" :key="n">
            <h4 v-if="s.data.resources">{{ resourceName(part.title) }}</h4>
            <p v-if="!part.data.usage?.length">
              За этот месяц расчётов нет. Это не означает нулевой расход.
            </p>
            <SourceList :items="part.data.usage || []" v-slot="{ item: u }"><p class="source-usage-row">
              <span class="source-branch-wrap"><button
                type="button"
                class="quiet-button source-branch-btn"
                @click="
                  emit(
                    'open',
                    'Учёт',
                    u.branch_id,
                    u.period
                      ? {
                          branch_id: u.branch_id,
                          resource_id: u.resource_id || part.title,
                          period: u.period,
                        }
                      : null,
                  )
                "
              >{{ branchName(u.branch_id) }}</button>:</span>
              {{
                u.quantity == null
                  ? 'Нет расчёта'
                  : `${number(u.quantity)}\u00a0${unitLabel(u.unit, u.resource_id || part.title)}`
              }},
              {{
                u.cost_rub == null
                  ? 'стоимость не рассчитана'
                  : money(u.cost_rub)
              }}.
              <span
                v-if="u.coverage !== 'complete' || u.cost_status !== 'complete'"
                >Данные неполные.</span
              >
            </p></SourceList>
            <p v-if="part.data.usage?.length">
              Отклонений: {{ part.data.alerts?.length || 0 }}.
            </p>
            <SourceList :items="part.data.alerts || []" v-slot="{ item: a }"><p>
              {{ branchName(a.branch_id) }}: {{ a.recommendation }}
            </p></SourceList>
          </section></template
        >
      </details>
      <p v-else-if="s.data?.error">{{ s.data.error }}</p>
    </template>
    <article v-for="a in actions()" :key="a.action_id" class="action-card">
      <h4>
        {{
          a.kind === 'prepare_work'
            ? 'Создать работу'
            : a.kind === 'prepare_assignment'
              ? 'Назначить исполнителя'
              : 'Изменить статус'
        }}
      </h4>
      <p>{{ branchName(a.branch_id) }}. {{ a.title }}</p>
      <dl>
        <template v-for="(val, key) in a.input" :key="key"
          ><template v-if="val"
            ><dt>{{ fields[key] || key }}</dt>
            <dd>{{ value(key, val) }}</dd></template
          ></template
        >
      </dl>
      <details v-if="a.before">
        <summary>Состояние до изменения</summary>
        <p>
          {{ statuses[a.before.status] }},
          {{ a.before.assignee || 'без исполнителя' }},
          {{ a.before.due_date || 'без срока' }}
        </p>
      </details>
      <p v-if="applied[a.action_id] || a.status === 'applied'" role="status">
        Применено. Изменение записано в журнале работы.
      </p>
      <template v-else
        ><p>Проверьте поля. Только это подтверждение изменит данные.</p>
        <Button
          type="button"
          size="small"
          :label="applying === a.action_id ? 'Применяю…' : 'Подтвердить изменение'"
          :loading="applying === a.action_id"
          :disabled="pending || !!applying"
          @click="confirm(a)"
        /></template
      >
      <p v-if="errors[a.action_id]" role="alert" class="notice notice-error">
        {{ errors[a.action_id] }}
      </p>
      <button
        v-if="applied[a.action_id]?.result?.work_id || a.work_id"
        class="quiet-button"
        type="button"
        @click="
          emit('work', {
            branch_id: a.branch_id,
            work_id: applied[a.action_id]?.result?.work_id || a.work_id,
          })
        "
      >
        Открыть работу
      </button>
    </article>
    <details>
      <summary @click="loadJournal">Журнал предложенных действий</summary>
      <p v-if="!journal.length">Действий в этой сессии пока нет.</p>
      <p v-if="errors.journal" role="alert">{{ errors.journal }}</p>
    </details>
  </div>
</template>
<style scoped>
.assistant-sources {
  margin-top: 10px;
  font-size: 13px;
  line-height: 1.5;
}
.assistant-sources details {
  margin: 8px 0;
  padding: 6px 10px;
  border: 1px solid var(--stroke);
  border-radius: 10px;
  background: var(--surface-soft);
}
.assistant-sources details details {
  margin: 8px 0 4px;
  background: var(--surface);
}
.assistant-sources summary {
  cursor: pointer;
  padding: 2px 0;
}
.source-context {
  display: block;
  margin-top: 2px;
  color: var(--muted);
  font-size: 12px;
}
.source-usage-row {
  line-height: 1.5;
  overflow-wrap: break-word;
}
.source-branch-wrap {
  display: inline;
  white-space: normal;
}
.source-branch-btn {
  display: inline;
  padding: 2px 7px;
  min-height: 28px;
  text-align: left;
  white-space: normal;
  vertical-align: baseline;
}
.work-link {
  display: inline-flex;
  text-align: left;
  margin-inline-end: 6px;
}
.action-card {
  border: 1px solid var(--stroke);
  border-left: 3px solid var(--accent);
  border-radius: 12px;
  background: var(--surface-soft);
  padding: 12px 14px;
  margin-top: 12px;
}
.action-card h4 {
  margin: 0 0 6px;
  color: var(--ink);
}
.action-card dl {
  display: grid;
  grid-template-columns: 104px 1fr;
  gap: 6px 10px;
  margin: 10px 0;
}
.action-card dt {
  color: var(--muted);
  font-size: 12.5px;
}
.action-card dd {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
