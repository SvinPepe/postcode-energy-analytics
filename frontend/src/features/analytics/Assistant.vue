<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import { api, branchPath, number } from "../../api";
const props = defineProps(["branches", "branch", "catalog", "role"]);
const emit = defineEmits(["plan", "open"]);
const visible = ref(false),
  branch = ref(props.branch),
  resource = ref("water"),
  period = ref("2026-10");
const models = ref([]),
  conversation = ref(""),
  model = ref("local"),
  question = ref(""),
  messages = ref([]),
  error = ref(""),
  busy = ref(false);
let controller,
  generation = 0;
const canPlan = computed(() =>
  ["operations", "admin", "branch_manager"].includes(props.role),
);
const remote = computed(
  () => models.value.find((m) => m.id === model.value)?.remote,
);
const status = {
  requested: "Ожидает назначения",
  assigned: "Назначена",
  in_progress: "В работе",
  completed: "Завершена",
  cancelled: "Отменена",
};
const typeName = (id) =>
  props.catalog?.work_types?.find((t) => t.id === id)?.name ||
  "Проверка расхода";
function clear() {
  if (conversation.value)
    api("/assistant/conversations/" + encodeURIComponent(conversation.value), {
      method: "DELETE",
    }).catch(() => {});
  conversation.value = "";
  generation++;
  controller?.abort();
  messages.value = [];
  busy.value = false;
  error.value = "";
}
watch([branch, resource, period, model], clear);
watch(
  () => props.branch,
  (value) => {
    branch.value = value;
  },
);
onUnmounted(clear);
onMounted(async () => {
  try {
    models.value = await api("/assistant/models");
  } catch (e) {
    error.value = e.message;
  }
});
async function ask() {
  const text = question.value.trim();
  if (!text || busy.value || !branch.value) return;
  const version = generation;
  controller = new AbortController();
  busy.value = true;
  error.value = "";
  messages.value.push({ question: text });
  question.value = "";
  try {
    const reply = await api(
      branchPath(branch.value) +
        "/assistant?resource_id=" +
        encodeURIComponent(resource.value) +
        "&period=" +
        encodeURIComponent(period.value),
      {
        method: "POST",
        body: {
          question: text,
          model: model.value,
          conversation_id: conversation.value,
        },
        signal: controller.signal,
      },
    );
    if (version === generation) {
      conversation.value = reply.conversation_id || "";
      messages.value.push({ reply });
    }
  } catch (e) {
    if (version === generation && e.name !== "AbortError")
      error.value = e.message;
  } finally {
    if (version === generation) busy.value = false;
  }
}
function plan() {
  const name =
    props.catalog?.resources?.find((r) => r.resource_id === resource.value)
      ?.name || "расхода";
  emit("plan", {
    branch_id: branch.value,
    title: `Проверка ${name.toLowerCase()} за ${period.value}`,
    work_type: "inspection",
  });
  visible.value = false;
}
function open(section) {
  emit("open", section, branch.value);
  visible.value = false;
}
</script>
<template>
  <button
    type="button"
    class="quiet-button assistant-launch"
    @click="visible = true"
  >
    Помощник
  </button>
  <Dialog
    v-model:visible="visible"
    modal
    header="Помощник по отделению"
    :style="{ width: '64rem', maxWidth: '96vw' }"
  >
    <div class="fields">
      <label
        >Отделение<select v-model="branch">
          <option v-for="b in branches" :key="b.branch_id" :value="b.branch_id">
            {{ b.name }}
          </option>
        </select></label
      >
      <label
        >Ресурс<select v-model="resource">
          <option
            v-for="r in catalog?.resources"
            :key="r.resource_id"
            :value="r.resource_id"
          >
            {{ r.name }}
          </option>
        </select></label
      >
      <label>Месяц<input v-model="period" type="month" required /></label>
      <label
        >Модель<select v-model="model">
          <option v-for="m in models" :key="m.id" :value="m.id">
            {{ m.name }}
          </option>
        </select></label
      >
    </div>
    <p v-if="remote" class="notice">
      Вопрос и необходимые данные выбранного отделения будут отправлены
      настроенному провайдеру. Не вводите персональные данные и секреты. ФИО
      исполнителей и тексты результатов работ сервер не передаёт.
    </p>
    <p v-else>
      Режим данных работает без внешней модели. Подключённые администратором
      модели появятся в списке.
    </p>
    <p>
      Можно уточнять предыдущие ответы: помощник учитывает до шести последних
      обменов репликами. Факты и права проверяются заново при каждом вопросе.
      Контекст хранится на сервере до 30 минут бездействия; при смене отделения,
      ресурса, месяца или модели диалог очищается.
    </p>
    <div class="assistant-messages" aria-live="polite">
      <article v-for="(m, i) in messages" :key="i" class="assistant-message">
        <p v-if="m.question"><strong>Вы:</strong> {{ m.question }}</p>
        <template v-else>
          <p class="assistant-answer">{{ m.reply.answer }}</p>
          <p class="notice">{{ m.reply.notice }}</p>
          <details v-for="s in m.reply.sources" :key="s.id" open>
            <summary>{{ s.title }}</summary>
            <template v-if="s.id === 'calculation'">
              <p v-if="s.data.status === 'unavailable'">{{ s.data.reason }}</p>
              <template v-else>
                <p>
                  Расход: {{ number(s.data.quantity) }} {{ s.data.unit }}.
                  Стоимость: {{ number(s.data.cost_rub) }} ₽.
                </p>
                <p
                  v-if="
                    s.data.coverage !== 'complete' ||
                    s.data.cost_status !== 'complete'
                  "
                >
                  Расчёт неполный. Откройте показания и тарифы для проверки.
                </p>
                <details>
                  <summary>Показания и применённые тарифы</summary>
                  <div v-for="meter in s.data.meters" :key="meter.meter_id">
                    <p v-for="r in meter.readings" :key="r.reading_date">
                      {{ r.reading_date }}: {{ number(r.value) }}
                      {{ s.data.unit }}
                    </p>
                    <p v-for="t in meter.tariffs" :key="t.tariff_id">
                      Тариф {{ number(t.rate_rub_per_unit) }} ₽/{{
                        s.data.unit
                      }}, {{ t.valid_from }} — {{ t.valid_until }}. Источник:
                      {{ t.source }}
                    </p>
                  </div>
                </details>
              </template>
            </template>
            <template v-if="s.id === 'alerts'">
              <p v-if="!s.data.length">
                Нет карточки отклонения по выбранным данным.
              </p>
              <div v-for="a in s.data" :key="a.alert_id">
                <p>{{ a.recommendation }}</p>
                <p v-for="signal in a.signals" :key="signal.basis">
                  Ориентир {{ number(signal.expected_quantity) }} {{ a.unit }},
                  превышение {{ number(signal.excess_quantity) }} {{ a.unit }},
                  стоимость превышения {{ number(signal.excess_cost_rub) }} ₽.
                </p>
              </div>
            </template>
            <template v-if="s.id === 'works'">
              <p>Всего работ: {{ s.data.total }}. {{ s.data.scope }}</p>
              <p>
                <span v-for="(count, key) in s.data.counts" :key="key"
                  >{{ status[key] || key }}: {{ count }}.
                </span>
              </p>
              <ul>
                <li v-for="w in s.data.items" :key="w.work_id">
                  {{ typeName(w.work_type) }}: {{ status[w.status] }}, срок
                  {{ w.due_date || "не задан" }}.
                </li>
              </ul>
              <p v-if="s.data.truncated">
                Показаны первые 40 работ. Полный список — в эксплуатации.
              </p>
            </template>
          </details>
          <small>Проверка: {{ m.reply.request_id }}</small>
        </template>
      </article>
    </div>
    <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
    <form class="fields" @submit.prevent="ask">
      <label class="assistant-question"
        >Вопрос<textarea
          v-model="question"
          maxlength="1200"
          required
          placeholder="Почему вырос расход и что проверить?"
        />
      </label>
      <Button
        type="submit"
        :label="busy ? 'Проверяю данные…' : 'Спросить'"
        :disabled="busy || !branch || !question.trim()"
      />
    </form>
    <div class="fields">
      <Button label="Открыть учёт" @click="open('Учёт')" />
      <Button
        v-if="role !== 'employee'"
        label="Открыть работы"
        @click="open('Эксплуатация')"
      />
      <Button
        v-if="canPlan && messages.some((m) => m.reply)"
        label="Подготовить плановую проверку"
        @click="plan"
      />
      <Button label="Очистить диалог" :disabled="busy" @click="clear" />
    </div>
    <p v-if="canPlan">
      Подготовка откроет редактируемую форму. Работа появится только после её
      сохранения вами.
    </p>
  </Dialog>
</template>
<style scoped>
.assistant-launch {
  width: 100%;
  justify-content: center;
  margin-top: 16px;
  min-height: 44px;
  cursor: pointer;
}
.assistant-message {
  padding: 12px 0;
  border-bottom: 1px solid var(--stroke);
}
.assistant-answer {
  white-space: pre-wrap;
}
.assistant-question {
  flex: 1;
  min-width: 240px;
}
textarea {
  width: 100%;
  min-height: 90px;
}
summary {
  cursor: pointer;
  padding: 10px 0;
  font-weight: 600;
}
details {
  margin: 8px 0;
}
</style>
