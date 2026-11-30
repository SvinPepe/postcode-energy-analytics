<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import { api, branchPath, number } from "../../api";
const props = defineProps([
  "branch",
  "branches",
  "role",
  "catalog",
  "draft",
  "scopeId",
  "navigationRequest",
]);
const emit = defineEmits(["draft-used", "navigation-used", "context"]);
const works = ref([]),
  reminders = ref([]),
  contractors = ref([]),
  error = ref(""),
  busy = ref(false),
  selected = ref(null),
  forms = ref({}),
  current = ref({});
const scope = ref(props.branch),
  status = ref(""),
  query = ref(""),
  view = ref("journal"),
  month = ref(
    new Intl.DateTimeFormat("en-CA", { timeZone: "Europe/Moscow" })
      .format(new Date())
      .slice(0, 7),
  ),
  showPlan = ref(false);
const plan = ref({
  title: "",
  work_type: "maintenance",
  assignee: "",
  due_date: "",
  contractor_id: "",
});
watch([scope, selected], () => emit("context", {branch_id:selected.value?.branch_id || scope.value || ""}), {immediate:true});
const names = {
  requested: "Ожидает назначения",
  assigned: "Назначена",
  in_progress: "В работе",
  completed: "Завершена",
  cancelled: "Отменена",
};
const workCount = (n) =>
  `${n} ${n % 100 >= 11 && n % 100 <= 14 ? "работ" : n % 10 === 1 ? "работа" : n % 10 >= 2 && n % 10 <= 4 ? "работы" : "работ"}`;
const today = () =>
  new Intl.DateTimeFormat("en-CA", { timeZone: "Europe/Moscow" }).format(
    new Date(),
  );
const dateLabel = (value) =>
  value
    ? new Intl.DateTimeFormat("ru-RU", {
        day: "numeric",
        month: "long",
        year: "numeric",
        timeZone: "UTC",
      }).format(new Date(value + "T12:00:00Z"))
    : "Без срока";
const feedback = ref("");
const reminderLimit = ref(30);
const assigneeNames = computed(() =>
  [...new Set(works.value.map((w) => w.assignee).filter(Boolean))].sort(),
);
watch([scope, status, query], () => {
  reminderLimit.value = 30;
});
const lateWorks = computed(() =>
  filtered.value
    .filter(overdue)
    .sort((a, b) => a.due_date.localeCompare(b.due_date)),
);
const upcomingWorks = computed(() =>
  filtered.value
    .filter(
      (w) =>
        w.due_date >= today() && !["completed", "cancelled"].includes(w.status),
    )
    .sort((a, b) => a.due_date.localeCompare(b.due_date)),
);
const calendarCells = computed(() => {
  if (!/^\d{4}-\d{2}$/.test(month.value)) return [];
  const [year, m] = month.value.split("-").map(Number);
  const offset = (new Date(Date.UTC(year, m - 1, 1)).getUTCDay() + 6) % 7;
  const count = new Date(Date.UTC(year, m, 0)).getUTCDate();
  return Array.from({ length: Math.ceil((offset + count) / 7) * 7 }, (_, i) => {
    const day = i - offset + 1;
    return day > 0 && day <= count
      ? `${month.value}-${String(day).padStart(2, "0")}`
      : null;
  });
});
const pickedDay = ref("");
const monthWorks = computed(() =>
  filtered.value
    .filter(
      (w) =>
        w.due_date?.startsWith(month.value) &&
        (!pickedDay.value || w.due_date === pickedDay.value),
    )
    .sort((a, b) => a.due_date.localeCompare(b.due_date)),
);
watch(month, () => {
  pickedDay.value = "";
});
function moveMonth(delta) {
  const [y, m] = month.value.split("-").map(Number);
  if (!y || !m) return;
  month.value = new Date(Date.UTC(y, m - 1 + delta, 1))
    .toISOString()
    .slice(0, 7);
}
const canPlan = computed(() =>
  ["operations", "admin", "branch_manager"].includes(props.role),
);
const branchName = (id) =>
  props.branches?.find((b) => b.branch_id === id)?.name || id;
const overdue = (w) =>
  w.due_date &&
  w.due_date <
    new Intl.DateTimeFormat("en-CA", { timeZone: "Europe/Moscow" }).format(
      new Date(),
    ) &&
  !["completed", "cancelled"].includes(w.status);
const filtered = computed(() =>
  works.value.filter(
    (w) =>
      (!scope.value || w.branch_id === scope.value) &&
      (!status.value ||
        (status.value === "overdue"
          ? overdue(w)
          : w.status === status.value)) &&
      (!query.value ||
        `${w.title || "Проверка расхода"} ${branchName(w.branch_id)} ${w.assignee || ""}`
          .toLowerCase()
          .includes(query.value.toLowerCase())),
  ),
);
const page = ref(1);
const pageCount = computed(() =>
  Math.max(1, Math.ceil(filtered.value.length / 30)),
);
const pageWorks = computed(() =>
  filtered.value.slice((page.value - 1) * 30, page.value * 30),
);
const filteredReminders = computed(() => {
  const ids = new Set(filtered.value.map((w) => w.work_id));
  return reminders.value.filter((r) => ids.has(r.work_id));
});
watch([scope, status, query], () => {
  page.value = 1;
});
const scopeKey = "energy.operations.scope." + props.scopeId;
if (props.scopeId) {
  const saved = sessionStorage.getItem(scopeKey);
  if (
    saved !== null &&
    (saved === "" || props.branches?.some((b) => b.branch_id === saved))
  )
    scope.value = saved;
}
watch(scope, (value) => {
  if (props.scopeId) sessionStorage.setItem(scopeKey, value);
});
const availableContractors = computed(() =>
  contractors.value.filter(
    (c) =>
      c.work_type === plan.value.work_type &&
      c.region_id ===
        props.branches?.find((b) => b.branch_id === scope.value)?.region_id,
  ),
);
async function load() {
  const [list, notes, people] = await Promise.all([
    api("/works"),
    api("/reminders"),
    api("/contractors"),
  ]);
  works.value = list;
  page.value = Math.min(page.value, pageCount.value);
  reminders.value = notes;
  contractors.value = people;
  forms.value = Object.fromEntries(
    list.map((w) => [
      w.work_id,
      {
        assignee: w.assignee || "",
        due_date: w.due_date || "",
        result: w.result || "",
        contractor_id: w.contractor_id || "",
      },
    ]),
  );
  if (selected.value)
    selected.value =
      list.find((w) => w.work_id === selected.value.work_id) || null;
}
async function run(action) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  feedback.value = "";
  try {
    await action();
    await load();
  } catch (e) {
    error.value = e.message;
  } finally {
    busy.value = false;
  }
}
async function open(w) {
  if (!w) return;
  error.value = "";
  feedback.value = "";
  selected.value = w;
  const k = w.current_calculation_ref;
  if (k?.resource_id && k?.period) {
    try {
      current.value[w.work_id] = await api(
        branchPath(w.branch_id) +
          "/calculation?resource_id=" +
          encodeURIComponent(k.resource_id) +
          "&period=" +
          encodeURIComponent(k.period),
      );
    } catch {
      current.value[w.work_id] = { unavailable: true };
    }
  }
}
const assign = (w) =>
  run(() =>
    api(branchPath(w.branch_id) + "/works/" + w.work_id, {
      method: "PATCH",
      body: {
        assignee: forms.value[w.work_id].assignee,
        due_date: forms.value[w.work_id].due_date,
      },
    }),
  );
const setContractor = (w) =>
  run(() =>
    api(branchPath(w.branch_id) + "/works/" + w.work_id + "/contractor", {
      method: "PUT",
      body: { contractor_id: forms.value[w.work_id].contractor_id },
    }),
  );
const workContractors = (w) =>
  contractors.value.filter(
    (c) =>
      c.work_type === (w.work_type || "inspection") &&
      c.region_id ===
        props.branches?.find((b) => b.branch_id === w.branch_id)?.region_id,
  );
const transition = (w, target) =>
  run(() =>
    api(branchPath(w.branch_id) + "/works/" + w.work_id + "/transition", {
      method: "POST",
      body: {
        from_status: w.status,
        status: target,
        result: forms.value[w.work_id].result,
      },
    }),
  );
async function create() {
  if (!scope.value) return;
  await run(async () => {
    const work = await api(branchPath(scope.value) + "/planned-works", {
      method: "POST",
      body: plan.value,
    });
    showPlan.value = false;
    plan.value = {
      title: "",
      work_type: "maintenance",
      assignee: "",
      due_date: "",
      contractor_id: "",
    };
    forms.value[work.work_id] = {
      assignee: work.assignee || "",
      due_date: work.due_date || "",
      result: work.result || "",
      contractor_id: work.contractor_id || "",
    };
    selected.value = work;
    feedback.value = "Работа создана";
  });
}
function applyDraft(draft) {
  if (!draft || !canPlan.value) return;
  scope.value = draft.branch_id;
  plan.value = {
    title: draft.title,
    work_type: draft.work_type,
    assignee: "",
    due_date: "",
    contractor_id: "",
  };
  showPlan.value = true;
  emit("draft-used");
}
watch(() => props.draft, applyDraft);
async function applyNavigation(request) {
  if (!request) return;
  scope.value = request.branch_id;
  status.value = "";
  query.value = "";
  selected.value = null;
  if (request.work_id) {
    const work = works.value.find((w) => w.work_id === request.work_id);
    if (work) await open(work);
  }
  emit("navigation-used");
}
watch(
  () => props.navigationRequest,
  (request) => {
    if (works.value.length) applyNavigation(request);
  },
);
const reloadWorks = () => run(async () => {});
onMounted(async () => {
  if (props.navigationRequest) scope.value = props.navigationRequest.branch_id;
  applyDraft(props.draft);
  await run(async () => {});
  await applyNavigation(props.navigationRequest);
  window.addEventListener("energy:works-changed", reloadWorks);
});
onUnmounted(() =>
  window.removeEventListener("energy:works-changed", reloadWorks),
);
</script>
<template>
  <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
  <p v-if="feedback" class="notice" role="status">{{ feedback }}</p>
  <section class="panel">
    <div class="fields">
      <label
        >Область просмотра<select
          v-model="scope"
          @change="
            selected = null;
            plan.contractor_id = '';
          "
        >
          <option value="">Все доступные отделения</option>
          <option v-for="b in branches" :key="b.branch_id" :value="b.branch_id">
            {{ b.name }}
          </option>
        </select></label
      >
      <label
        >Статус<select v-model="status">
          <option value="">Все</option>
          <option value="overdue">Просроченные</option>
          <option v-for="(label, key) in names" :key="key" :value="key">
            {{ label }}
          </option>
        </select></label
      >
      <label
        >Поиск<input
          v-model="query"
          placeholder="Работа, отделение, исполнитель"
      /></label>
      <Button
        v-if="canPlan"
        label="Запланировать работу"
        :disabled="!scope || busy"
        @click="
          error = '';
          feedback = '';
          showPlan = true;
        "
      /><Button
        label="Обновить"
        :disabled="busy"
        @click="run(async () => {})"
      />
    </div>
    <p v-if="canPlan && !scope">
      Выберите отделение, чтобы запланировать работу.
    </p>
    <div class="tabs">
      <button
        v-for="(label, key) in {
          journal: 'Журнал',
          calendar: 'Календарь',
          reminders: 'Напоминания',
        }"
        :key="key"
        :aria-pressed="view === key"
        @click="view = key"
      >
        {{ label }}
      </button>
    </div>
  </section>
  <Dialog
    v-model:visible="showPlan"
    modal
    header="Запланировать работу"
    :style="{ width: '44rem', maxWidth: '95vw' }"
    :closable="!busy"
    :close-on-escape="!busy"
  >
    <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
    <form v-if="scope" class="planning-form" @submit.prevent="create">
      <h2>Новая работа: {{ branchName(scope) }}</h2>
      <label
        >Название<input v-model="plan.title" required maxlength="500"
      /></label>
      <label
        >Вид<select
          v-model="plan.work_type"
          required
          @change="plan.contractor_id = ''"
        >
          <option
            v-for="t in catalog?.work_types || []"
            :key="t.id"
            :value="t.id"
          >
            {{ t.name }}
          </option>
        </select></label
      >
      <label v-if="role === 'operations'"
        >Исполнитель<input
          v-model="plan.assignee"
          list="operation-assignees"
          maxlength="200"
          placeholder="Имя сотрудника или бригады"
      /></label>
      <p v-if="role === 'operations'">
        Укажите сотрудника или бригаду. Назначение не выдаёт доступ к сайту.
      </p>
      <label>Срок<input type="date" v-model="plan.due_date" required /></label>
      <label
        >Подрядчик<select v-model="plan.contractor_id">
          <option value="">Без подрядчика</option>
          <option
            v-for="c in availableContractors"
            :key="c.contractor_id"
            :value="c.contractor_id"
          >
            {{ c.name }}
          </option>
        </select></label
      >
      <div class="planning-actions">
        <Button type="submit" label="Создать работу" :disabled="busy" />
        <Button
          type="button"
          label="Отмена"
          severity="secondary"
          :disabled="busy"
          @click="showPlan = false"
        />
      </div>
    </form>
  </Dialog>
  <section v-if="view === 'journal'" class="panel">
    <p>{{ workCount(filtered.length) }}</p>
    <p v-if="!filtered.length">
      Работ по выбранным фильтрам нет. Измените отделение, статус или поиск.
    </p>
    <button
      v-for="w in pageWorks"
      :key="w.work_id"
      class="work-row"
      @click="open(w)"
    >
      <strong>{{ w.title || "Проверка расхода" }}</strong
      ><span>{{ branchName(w.branch_id) }}</span
      ><span>{{ names[w.status] }}</span
      ><span :class="{ late: overdue(w) }"
        >{{ dateLabel(w.due_date)
        }}{{ overdue(w) ? " — просрочено" : "" }}</span
      >
    </button>
    <nav class="tabs" aria-label="Страницы журнала" v-if="pageCount > 1">
      <Button label="Назад" :disabled="page === 1" @click="page--" />
      <span>Страница {{ page }} из {{ pageCount }}</span>
      <Button label="Далее" :disabled="page === pageCount" @click="page++" />
    </nav>
  </section>
  <section v-if="view === 'calendar'" class="panel">
    <div class="calendar-toolbar">
      <Button
        label="Предыдущий месяц"
        severity="secondary"
        @click="moveMonth(-1)"
      />
      <label>Месяц<input type="month" v-model="month" /></label>
      <Button
        label="Следующий месяц"
        severity="secondary"
        @click="moveMonth(1)"
      />
    </div>
    <div class="calendar-grid" aria-label="Календарь сроков">
      <span
        v-for="day in ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс']"
        :key="day"
        class="weekday"
        >{{ day }}</span
      >
      <template v-for="(day, index) in calendarCells" :key="index">
        <button
          v-if="day"
          type="button"
          :class="{ today: day === today(), chosen: day === pickedDay }"
          :aria-pressed="day === pickedDay"
          :aria-label="
            dateLabel(day) +
            ', работ: ' +
            filtered.filter((w) => w.due_date === day).length
          "
          @click="pickedDay = pickedDay === day ? '' : day"
        >
          <strong>{{ Number(day.slice(-2)) }}</strong>
          <small
            class="calendar-count-full"
            v-if="filtered.some((w) => w.due_date === day)"
            >{{
              workCount(filtered.filter((w) => w.due_date === day).length)
            }}</small
          >
          <small
            class="calendar-count-compact"
            v-if="filtered.some((w) => w.due_date === day)"
            >{{ filtered.filter((w) => w.due_date === day).length }}</small
          >
        </button>
        <span v-else class="calendar-blank" />
      </template>
    </div>
    <h3>{{ pickedDay ? dateLabel(pickedDay) : "Работы за месяц" }}</h3>
    <button v-if="pickedDay" class="quiet-button" @click="pickedDay = ''">
      Показать весь месяц
    </button>
    <section>
      <button
        v-for="w in monthWorks"
        :key="w.work_id"
        class="work-row"
        @click="open(w)"
      >
        {{ dateLabel(w.due_date) }} — {{ w.title || "Проверка расхода" }} —
        {{ branchName(w.branch_id) }} —
        {{ names[w.status] }}
      </button>
    </section>
    <p v-if="!monthWorks.length">На выбранные даты работ нет.</p>
  </section>
  <section v-if="view === 'reminders'" class="panel">
    <h2>Просроченные работы</h2>
    <button
      v-for="w in lateWorks.slice(0, reminderLimit)"
      :key="w.work_id"
      class="work-row"
      @click="open(w)"
    >
      {{ dateLabel(w.due_date) }} — {{ w.title || "Проверка расхода" }} —
      {{ branchName(w.branch_id) }}
    </button>
    <p v-if="!lateWorks.length">Просроченных работ нет.</p>
    <h2>Ближайшие сроки</h2>
    <button
      v-for="w in upcomingWorks.slice(0, reminderLimit)"
      :key="w.work_id"
      class="work-row"
      @click="open(w)"
    >
      {{ dateLabel(w.due_date) }} — {{ w.title || "Проверка расхода" }} —
      {{ branchName(w.branch_id) }}
    </button>
    <p v-if="!upcomingWorks.length">Предстоящих сроков нет.</p>
    <h2>Напоминания по работам</h2>
    <button
      v-for="r in filteredReminders.slice(0, reminderLimit)"
      :key="r.reminder_id"
      class="work-row"
      @click="open(works.find((w) => w.work_id === r.work_id))"
    >
      {{ dateLabel(r.scheduled_on) }} — {{ r.title || "Проверка расхода" }} —
      {{ branchName(r.branch_id) }}
    </button>
    <p v-if="!filteredReminders.length">Ожидающих напоминаний нет.</p>
    <Button
      v-if="
        Math.max(
          lateWorks.length,
          upcomingWorks.length,
          filteredReminders.length,
        ) > reminderLimit
      "
      label="Показать ещё"
      severity="secondary"
      @click="reminderLimit += 30"
    />
  </section>
  <Dialog
    :visible="!!selected"
    modal
    header="Карточка работы"
    :style="{ width: '48rem', maxWidth: '95vw' }"
    @update:visible="selected = null"
  >
    <section v-if="selected" aria-label="Карточка работы">
      <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
      <p v-if="feedback" class="notice" role="status">{{ feedback }}</p>
      <h2>{{ selected.title || "Проверка расхода" }}</h2>
      <p>{{ branchName(selected.branch_id) }} — {{ names[selected.status] }}</p>
      <p>{{ selected.original_basis?.recommendation }}</p>
      <template v-if="selected.current_calculation_ref?.resource_id"
        ><p class="notice">
          Ресурс:
          {{
            catalog?.resources?.find(
              (r) =>
                r.resource_id === selected.current_calculation_ref.resource_id,
            )?.name || selected.current_calculation_ref.resource_id
          }}. Период основания: {{ selected.original_basis?.period }}; текущий
          расчёт за {{ selected.current_calculation_ref.period }}.
        </p>
        <p>
          При запросе: {{ number(selected.original_basis.actual_quantity) }}
          {{ selected.original_basis.unit }}
        </p>
        <p>
          Сейчас:
          {{
            current[selected.work_id]?.unavailable
              ? "Расчёт недоступен"
              : number(current[selected.work_id]?.quantity)
          }}
          {{ current[selected.work_id]?.unit }}
        </p></template
      >
      <p>
        Исполнитель: {{ selected.assignee || "Не назначен" }}. Срок:
        {{ dateLabel(selected.due_date) }}
      </p>
      <p v-if="selected.contractor_id">
        Подрядчик:
        {{
          contractors.find((c) => c.contractor_id === selected.contractor_id)
            ?.name || selected.contractor_id
        }}
      </p>
      <p v-if="selected.result">Результат: {{ selected.result }}</p>
      <template v-if="role === 'operations'"
        ><form
          v-if="['requested', 'assigned'].includes(selected.status)"
          class="planning-form"
          @submit.prevent="assign(selected)"
        >
          <label
            >Исполнитель<input
              v-model="forms[selected.work_id].assignee"
              list="operation-assignees"
              required
              maxlength="200"
            /><small
              >Свободный текст: имя сотрудника или бригады. Права доступа не
              меняются.</small
            ></label
          ><label
            >Срок<input
              type="date"
              v-model="forms[selected.work_id].due_date"
              required /></label
          ><Button
            type="submit"
            label="Сохранить назначение"
            :disabled="busy"
          />
          <label
            >Подрядчик<select v-model="forms[selected.work_id].contractor_id">
              <option value="">Без подрядчика</option>
              <option
                v-for="c in workContractors(selected)"
                :key="c.contractor_id"
                :value="c.contractor_id"
              >
                {{ c.name }}
              </option>
            </select></label
          >
          <Button
            type="button"
            label="Сохранить подрядчика"
            :disabled="busy"
            @click="setContractor(selected)"
          />
        </form>
        <div
          v-if="!['completed', 'cancelled'].includes(selected.status)"
          class="planning-form"
        >
          <label
            >Результат или причина отмены<textarea
              v-model="forms[selected.work_id].result"
              maxlength="4000"
            /></label
          ><Button
            v-if="selected.status === 'assigned'"
            label="Начать работу"
            :disabled="busy"
            @click="transition(selected, 'in_progress')"
          /><Button
            v-if="selected.status === 'in_progress'"
            label="Завершить работу"
            :disabled="busy || !forms[selected.work_id].result.trim()"
            @click="transition(selected, 'completed')"
          /><Button
            label="Отменить работу"
            :disabled="busy || !forms[selected.work_id].result.trim()"
            @click="transition(selected, 'cancelled')"
          /></div
      ></template>
    </section>
  </Dialog>
  <datalist id="operation-assignees">
    <option v-for="name in assigneeNames" :key="name" :value="name" />
  </datalist>
</template>
<style scoped>
.tabs {
  display: flex;
  gap: 8px;
  margin-top: 16px;
  flex-wrap: wrap;
}
.tabs button,
.work-row {
  padding: 14px;
  border: 1px solid #dce1e9;
  border-radius: 8px;
  background: transparent;
  color: inherit;
  cursor: pointer;
  text-align: left;
}
.tabs [aria-pressed="true"] {
  background: #e8edff;
}
.work-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  width: 100%;
  margin-bottom: 8px;
}
.work-row:hover,
.work-row:focus-visible {
  background: #f0f3ff;
}
.work-row strong {
  flex: 1;
}
.late {
  color: #a32920;
}
textarea {
  min-height: 96px;
}
.fields h2 {
  width: 100%;
}
.planning-form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 20px;
  align-items: end;
}
.planning-form h2,
.planning-form label:first-of-type {
  grid-column: 1/-1;
}
.planning-form label {
  margin: 0;
}
.calendar-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.calendar-grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 6px;
  margin: 16px 0 24px;
}
.calendar-grid button {
  min-height: 76px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 10px;
  border: 1px solid var(--stroke);
  border-radius: 8px;
  color: var(--ink);
  background: var(--surface);
  cursor: pointer;
}
.calendar-grid button:hover {
  background: var(--blue-soft);
}
.calendar-grid button.chosen {
  background: var(--blue-selected);
  border-color: var(--accent);
}
.calendar-grid button.today strong {
  text-decoration: underline;
  text-underline-offset: 4px;
}
.calendar-grid small {
  color: var(--accent);
}
.calendar-count-compact {
  display: none;
}
.planning-actions {
  grid-column: 1/-1;
  position: sticky;
  bottom: 0;
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
  background: var(--surface);
  padding: 8px 0;
  z-index: 1;
}
.weekday {
  text-align: center;
  color: var(--muted);
  padding: 6px;
}
.work-row:focus-visible,
.calendar-grid button:focus-visible,
.tabs button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
@media (max-width: 700px) {
  .calendar-grid button .calendar-count-full {
    display: none;
  }
  .calendar-grid button .calendar-count-compact {
    display: block;
    font-size: 12px;
  }
  .planning-form {
    grid-template-columns: 1fr;
  }
  .calendar-grid {
    gap: 3px;
  }
  .calendar-grid button {
    min-height: 62px;
    padding: 6px;
    font-size: 12px;
  }
  .work-row {
    align-items: flex-start;
    flex-direction: column;
    gap: 6px;
  }
}
</style>
