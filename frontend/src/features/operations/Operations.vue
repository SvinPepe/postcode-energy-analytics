<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from "vue";
import Button from "primevue/button";
import Dialog from "primevue/dialog";
import Drawer from "primevue/drawer";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import Tab from "primevue/tab";
import TabList from "primevue/tablist";
import TabPanel from "primevue/tabpanel";
import TabPanels from "primevue/tabpanels";
import Tabs from "primevue/tabs";
import Tag from "primevue/tag";
import Textarea from "primevue/textarea";
import { useToast } from "primevue/usetoast";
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
const toast = useToast();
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
const statusSeverities = {
  requested: "warn",
  assigned: "info",
  in_progress: "contrast",
  completed: "success",
  cancelled: "secondary",
};

const scopeOptions = computed(() => [
  { branch_id: "__all__", name: "Все доступные отделения" },
  ...(props.branches || []),
]);
const statusOptions = computed(() => [
  { value: "__all__", label: "Все статусы" },
  { value: "overdue", label: "Просроченные" },
  ...Object.entries(names).map(([value, label]) => ({ value, label })),
]);
const scopeSelect = computed({
  get: () => scope.value || "__all__",
  set: (v) => { scope.value = v === "__all__" ? "" : v },
});
const statusSelect = computed({
  get: () => status.value || "__all__",
  set: (v) => { status.value = v === "__all__" ? "" : v },
});
const workTypeOptions = computed(() => props.catalog?.work_types || []);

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
const overdue = (w) =>
  w.due_date &&
  w.due_date <
    new Intl.DateTimeFormat("en-CA", { timeZone: "Europe/Moscow" }).format(
      new Date(),
    ) &&
  !["completed", "cancelled"].includes(w.status);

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
const activeCount = computed(
  () => filtered.value.filter((w) => !["completed", "cancelled"].includes(w.status)).length,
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
  ["operations", "admin", "branch_manager", "city_manager"].includes(props.role),
);
const branchName = (id) =>
  props.branches?.find((b) => b.branch_id === id)?.name || id;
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
const availableContractors = computed(() => [
  { contractor_id: "", name: "Без подрядчика" },
  ...contractors.value.filter(
    (c) =>
      c.work_type === plan.value.work_type &&
      c.region_id ===
        props.branches?.find((b) => b.branch_id === scope.value)?.region_id,
  ),
]);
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
async function run(action, toastTitle = "") {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  feedback.value = "";
  try {
    await action();
    await load();
    if (toastTitle) toast.add({ severity: "success", summary: toastTitle, life: 2600 });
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
  run(
    () =>
      api(branchPath(w.branch_id) + "/works/" + w.work_id, {
        method: "PATCH",
        body: {
          assignee: forms.value[w.work_id].assignee,
          due_date: forms.value[w.work_id].due_date,
        },
      }),
    "Назначение сохранено",
  );
const setContractor = (w) =>
  run(
    () =>
      api(branchPath(w.branch_id) + "/works/" + w.work_id + "/contractor", {
        method: "PUT",
        body: { contractor_id: forms.value[w.work_id].contractor_id },
      }),
    "Подрядчик обновлён",
  );
const workContractors = (w) => [
  { contractor_id: "", name: "Без подрядчика" },
  ...contractors.value.filter(
    (c) =>
      c.work_type === (w.work_type || "inspection") &&
      c.region_id ===
        props.branches?.find((b) => b.branch_id === w.branch_id)?.region_id,
  ),
];
const transition = (w, target) =>
  run(
    () =>
      api(branchPath(w.branch_id) + "/works/" + w.work_id + "/transition", {
        method: "POST",
        body: {
          from_status: w.status,
          status: target,
          result: forms.value[w.work_id].result,
        },
      }),
    `Статус изменён: ${names[target] || target}`,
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
  }, "Работа создана");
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
  <p v-if="feedback" class="notice notice-info" role="status">{{ feedback }}</p>

  <section class="panel ops-controls">
    <div class="ops-filter-grid">
      <label>
        Область просмотра
        <Select
          v-model="scopeSelect"
          :options="scopeOptions"
          optionLabel="name"
          optionValue="branch_id"
          filter
          filterPlaceholder="Найти отделение"
          @change="selected = null; plan.contractor_id = ''"
        />
      </label>
      <label>
        Статус
        <Select
          v-model="statusSelect"
          :options="statusOptions"
          optionLabel="label"
          optionValue="value"
        />
      </label>
      <label>
        Поиск
        <InputText v-model="query" placeholder="Работа, отделение, исполнитель" />
      </label>
      <div class="ops-toolbar-actions">
        <Button
          v-if="canPlan"
          label="Запланировать работу"
          :disabled="!scope || busy"
          @click="error = ''; feedback = ''; showPlan = true"
        />
        <Button
          label="Обновить"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="run(async () => {})"
        />
      </div>
    </div>
    <p v-if="canPlan && !scope" class="muted ops-hint">
      Выберите конкретное отделение в «Области просмотра», чтобы запланировать работу.
    </p>
  </section>

  <div class="kpi-grid">
    <div class="kpi-card">
      <small>Работ по фильтру</small>
      <strong>{{ filtered.length }}</strong>
    </div>
    <div class="kpi-card">
      <small>Активные (в работе и ожидают)</small>
      <strong>{{ activeCount }}</strong>
    </div>
    <div class="kpi-card" :class="{ 'kpi-danger': lateWorks.length > 0 }">
      <small>Просроченные работы</small>
      <strong>{{ lateWorks.length }}</strong>
    </div>
  </div>

  <section class="panel ops-workspace">
    <Tabs v-model:value="view">
      <TabList>
        <Tab value="journal">Журнал ({{ filtered.length }})</Tab>
        <Tab value="calendar">Календарь</Tab>
        <Tab value="reminders">
          Напоминания ({{ lateWorks.length + filteredReminders.length }})
        </Tab>
      </TabList>
      <TabPanels>
        <TabPanel value="journal" class="ops-tab-panel">
          <p class="muted">{{ workCount(filtered.length) }}</p>
          <p v-if="!filtered.length" class="muted">
            Работ по выбранным фильтрам нет. Измените отделение, статус или поиск.
          </p>
          <div class="work-list">
            <button
              v-for="w in pageWorks"
              :key="w.work_id"
              type="button"
              class="work-row"
              @click="open(w)"
            >
              <div class="work-row-main">
                <strong>{{ w.title || "Проверка расхода" }}</strong>
                <small>
                  {{ branchName(w.branch_id) }}
                  <template v-if="w.assignee"> · {{ w.assignee }}</template>
                </small>
              </div>
              <div class="work-row-meta">
                <Tag :value="names[w.status]" :severity="statusSeverities[w.status] || 'info'" />
                <Tag v-if="overdue(w)" value="Просрочено" severity="danger" />
                <span class="work-date" :class="{ late: overdue(w) }">
                  {{ dateLabel(w.due_date) }}
                </span>
              </div>
            </button>
          </div>
          <nav class="ops-pagination" aria-label="Страницы журнала" v-if="pageCount > 1">
            <Button label="Назад" severity="secondary" outlined size="small" :disabled="page === 1" @click="page--" />
            <span class="muted">Страница {{ page }} из {{ pageCount }}</span>
            <Button label="Далее" severity="secondary" outlined size="small" :disabled="page === pageCount" @click="page++" />
          </nav>
        </TabPanel>

        <TabPanel value="calendar" class="ops-tab-panel">
          <div class="calendar-toolbar">
            <Button
              label="← Предыдущий"
              severity="secondary"
              outlined
              size="small"
              @click="moveMonth(-1)"
            />
            <label class="calendar-month">Месяц<input type="month" v-model="month" /></label>
            <Button
              label="Следующий →"
              severity="secondary"
              outlined
              size="small"
              @click="moveMonth(1)"
            />
          </div>
          <div class="calendar-grid" aria-label="Календарь сроков">
            <span
              v-for="day in ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс']"
              :key="day"
              class="weekday"
            >{{ day }}</span>
            <template v-for="(day, index) in calendarCells" :key="index">
              <button
                v-if="day"
                type="button"
                :class="{ today: day === today(), chosen: day === pickedDay }"
                :aria-pressed="day === pickedDay"
                :aria-label="dateLabel(day) + ', работ: ' + filtered.filter((w) => w.due_date === day).length"
                @click="pickedDay = pickedDay === day ? '' : day"
              >
                <strong>{{ Number(day.slice(-2)) }}</strong>
                <small
                  class="calendar-count-full"
                  v-if="filtered.some((w) => w.due_date === day)"
                >{{ workCount(filtered.filter((w) => w.due_date === day).length) }}</small>
                <small
                  class="calendar-count-compact"
                  v-if="filtered.some((w) => w.due_date === day)"
                >{{ filtered.filter((w) => w.due_date === day).length }}</small>
              </button>
              <span v-else class="calendar-blank" />
            </template>
          </div>
          <div class="toolbar">
            <h3>{{ pickedDay ? dateLabel(pickedDay) : "Работы за месяц" }}</h3>
            <button v-if="pickedDay" class="quiet-button" @click="pickedDay = ''">
              Показать весь месяц
            </button>
          </div>
          <div class="work-list">
            <button
              v-for="w in monthWorks"
              :key="w.work_id"
              type="button"
              class="work-row"
              @click="open(w)"
            >
              <div class="work-row-main">
                <strong>{{ w.title || "Проверка расхода" }}</strong>
                <small>{{ branchName(w.branch_id) }} · {{ dateLabel(w.due_date) }}</small>
              </div>
              <div class="work-row-meta">
                <Tag :value="names[w.status]" :severity="statusSeverities[w.status] || 'info'" />
              </div>
            </button>
          </div>
          <p v-if="!monthWorks.length" class="muted">На выбранные даты работ нет.</p>
        </TabPanel>

        <TabPanel value="reminders" class="ops-tab-panel">
          <div class="reminder-section">
            <h3>Просроченные работы</h3>
            <div class="work-list" v-if="lateWorks.length">
              <button
                v-for="w in lateWorks.slice(0, reminderLimit)"
                :key="w.work_id"
                type="button"
                class="work-row"
                @click="open(w)"
              >
                <div class="work-row-main">
                  <strong>{{ w.title || "Проверка расхода" }}</strong>
                  <small>{{ branchName(w.branch_id) }} · срок {{ dateLabel(w.due_date) }}</small>
                </div>
                <Tag value="Просрочено" severity="danger" />
              </button>
            </div>
            <p v-else class="muted">Просроченных работ нет.</p>
          </div>

          <div class="reminder-section">
            <h3>Ближайшие сроки</h3>
            <div class="work-list" v-if="upcomingWorks.length">
              <button
                v-for="w in upcomingWorks.slice(0, reminderLimit)"
                :key="w.work_id"
                type="button"
                class="work-row"
                @click="open(w)"
              >
                <div class="work-row-main">
                  <strong>{{ w.title || "Проверка расхода" }}</strong>
                  <small>{{ branchName(w.branch_id) }} · срок {{ dateLabel(w.due_date) }}</small>
                </div>
                <Tag :value="names[w.status]" :severity="statusSeverities[w.status] || 'info'" />
              </button>
            </div>
            <p v-else class="muted">Предстоящих сроков нет.</p>
          </div>

          <div class="reminder-section">
            <h3>Напоминания по работам</h3>
            <div class="work-list" v-if="filteredReminders.length">
              <button
                v-for="r in filteredReminders.slice(0, reminderLimit)"
                :key="r.reminder_id"
                type="button"
                class="work-row"
                @click="open(works.find((w) => w.work_id === r.work_id))"
              >
                <div class="work-row-main">
                  <strong>{{ r.title || "Проверка расхода" }}</strong>
                  <small>{{ branchName(r.branch_id) }} · {{ dateLabel(r.scheduled_on) }}</small>
                </div>
              </button>
            </div>
            <p v-else class="muted">Ожидающих напоминаний нет.</p>
          </div>

          <Button
            v-if="Math.max(lateWorks.length, upcomingWorks.length, filteredReminders.length) > reminderLimit"
            label="Показать ещё"
            severity="secondary"
            outlined
            @click="reminderLimit += 30"
          />
        </TabPanel>
      </TabPanels>
    </Tabs>
  </section>

  <Dialog
    v-model:visible="showPlan"
    modal
    blockScroll
    header="Запланировать работу"
    class="plan-dialog"
    :style="{ width: '44rem', maxWidth: '95vw' }"
    :closable="!busy"
    :close-on-escape="!busy"
  >
    <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
    <form v-if="scope" class="planning-form" @submit.prevent="create">
      <h3>Новая работа: {{ branchName(scope) }}</h3>
      <label>
        Название
        <InputText v-model="plan.title" required maxlength="500" />
      </label>
      <label>
        Вид работы
        <Select
          v-model="plan.work_type"
          :options="workTypeOptions"
          optionLabel="name"
          optionValue="id"
          appendTo="self"
          @change="plan.contractor_id = ''"
        />
      </label>
      <label v-if="role === 'operations'">
        Исполнитель
        <InputText
          v-model="plan.assignee"
          list="operation-assignees"
          maxlength="200"
          placeholder="Имя сотрудника или бригады"
        />
      </label>
      <p v-if="role === 'operations'" class="muted full-span">
        Укажите сотрудника или бригаду. Назначение не выдаёт доступ к сайту.
      </p>
      <label>Срок<input type="date" v-model="plan.due_date" required /></label>
      <label>
        Подрядчик
        <Select
          v-model="plan.contractor_id"
          :options="availableContractors"
          optionLabel="name"
          optionValue="contractor_id"
          placeholder="Без подрядчика"
          appendTo="self"
        />
      </label>
      <div class="planning-actions">
        <Button type="submit" label="Создать работу" :disabled="busy" />
        <Button
          type="button"
          label="Отмена"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="showPlan = false"
        />
      </div>
    </form>
  </Dialog>

  <Drawer
    :visible="!!selected"
    position="right"
    header="Карточка работы"
    class="app-drawer"
    @update:visible="selected = null"
  >
    <section v-if="selected" class="work-drawer" aria-label="Карточка работы">
      <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
      <p v-if="feedback" class="notice notice-info" role="status">{{ feedback }}</p>

      <div class="work-drawer-head">
        <div class="work-tags">
          <Tag :value="names[selected.status]" :severity="statusSeverities[selected.status] || 'info'" />
          <Tag v-if="overdue(selected)" value="Просрочено" severity="danger" />
        </div>
        <h2>{{ selected.title || "Проверка расхода" }}</h2>
        <small>{{ branchName(selected.branch_id) }}</small>
      </div>

      <p v-if="selected.original_basis?.recommendation" class="work-rec">
        {{ selected.original_basis.recommendation }}
      </p>

      <div v-if="selected.current_calculation_ref?.resource_id" class="basis-compare">
        <div class="basis-box">
          <small>Основание при запросе ({{ selected.original_basis?.period }})</small>
          <strong>
            {{ number(selected.original_basis.actual_quantity) }}
            {{ selected.original_basis.unit }}
          </strong>
        </div>
        <div class="basis-box">
          <small>Текущий расчёт ({{ selected.current_calculation_ref.period }})</small>
          <strong>
            {{
              current[selected.work_id]?.unavailable
                ? "Расчёт недоступен"
                : `${number(current[selected.work_id]?.quantity)} ${current[selected.work_id]?.unit || ""}`
            }}
          </strong>
        </div>
      </div>

      <dl class="work-meta-grid">
        <div>
          <dt>Исполнитель</dt>
          <dd>{{ selected.assignee || "Не назначен" }}</dd>
        </div>
        <div>
          <dt>Срок</dt>
          <dd>{{ dateLabel(selected.due_date) }}</dd>
        </div>
        <div v-if="selected.contractor_id">
          <dt>Подрядчик</dt>
          <dd>
            {{
              contractors.find((c) => c.contractor_id === selected.contractor_id)?.name ||
              selected.contractor_id
            }}
          </dd>
        </div>
        <div v-if="selected.result" class="full-span">
          <dt>Результат</dt>
          <dd>{{ selected.result }}</dd>
        </div>
      </dl>

      <template v-if="role === 'operations'">
        <form
          v-if="['requested', 'assigned'].includes(selected.status)"
          class="drawer-form"
          @submit.prevent="assign(selected)"
        >
          <h3>Назначение</h3>
          <label>
            Исполнитель
            <InputText
              v-model="forms[selected.work_id].assignee"
              list="operation-assignees"
              required
              maxlength="200"
            />
            <small>Свободный текст: имя сотрудника или бригады. Права доступа не меняются.</small>
          </label>
          <label>
            Срок
            <input type="date" v-model="forms[selected.work_id].due_date" required />
          </label>
          <Button type="submit" label="Сохранить назначение" :disabled="busy" />

          <div class="contractor-row">
            <label>
              Подрядчик
              <Select
                v-model="forms[selected.work_id].contractor_id"
                :options="workContractors(selected)"
                optionLabel="name"
                optionValue="contractor_id"
                placeholder="Без подрядчика"
              />
            </label>
            <Button
              type="button"
              label="Сохранить подрядчика"
              severity="secondary"
              outlined
              :disabled="busy"
              @click="setContractor(selected)"
            />
          </div>
        </form>
      </template>

        <div
          v-if="(role === 'operations' && !['completed', 'cancelled'].includes(selected.status)) || (role === 'branch_manager' && ['assigned', 'in_progress'].includes(selected.status))"
          class="drawer-form"
        >
          <h3>Ход выполнения</h3>
          <label>
            {{ role === 'operations' ? 'Результат или причина отмены' : 'Результат работы' }}
            <Textarea
              v-model="forms[selected.work_id].result"
              rows="3"
              maxlength="4000"
              autoResize
            />
          </label>
          <div class="transition-actions">
            <Button
              v-if="selected.status === 'assigned'"
              label="Начать работу"
              :disabled="busy"
              @click="transition(selected, 'in_progress')"
            />
            <Button
              v-if="selected.status === 'in_progress'"
              label="Завершить работу"
              :disabled="busy || !forms[selected.work_id].result.trim()"
              @click="transition(selected, 'completed')"
            />
            <Button
              v-if="role === 'operations'"
              label="Отменить работу"
              severity="danger"
              outlined
              :disabled="busy || !forms[selected.work_id].result.trim()"
              @click="transition(selected, 'cancelled')"
            />
          </div>
        </div>
    </section>
  </Drawer>

  <datalist id="operation-assignees">
    <option v-for="name in assigneeNames" :key="name" :value="name" />
  </datalist>
</template>

<style scoped>
.ops-filter-grid {
  display: grid;
  grid-template-columns: minmax(190px, 1.3fr) minmax(160px, 1fr) minmax(190px, 1.2fr) auto;
  align-items: end;
  gap: 12px 14px;
}
.ops-filter-grid label {
  margin: 0;
}
.ops-filter-grid :deep(input) {
  width: 100%;
}
.ops-toolbar-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.ops-hint {
  margin: 10px 0 0;
}
.ops-tab-panel {
  padding-top: 14px;
}
.work-list {
  display: grid;
  gap: 8px;
}
.work-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  width: 100%;
  padding: 13px 15px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface);
  color: inherit;
  cursor: pointer;
  text-align: left;
  transition: border-color .15s ease, background .15s ease;
}
.work-row:hover,
.work-row:focus-visible {
  border-color: #93a9ff;
  background: var(--surface-tint);
}
.work-row-main {
  min-width: 0;
}
.work-row-main strong {
  display: block;
  font-size: 14.5px;
  margin-bottom: 2px;
}
.work-row-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  flex-shrink: 0;
}
.work-date {
  font-size: 13px;
  color: var(--muted);
  white-space: nowrap;
}
.late {
  color: var(--danger-ink);
  font-weight: 600;
}
.ops-pagination {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 14px;
}
.reminder-section {
  margin-bottom: 20px;
}
.reminder-section h3 {
  margin: 0 0 10px;
}
.planning-form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 18px;
  align-items: end;
}
.planning-form h3,
.planning-form .full-span {
  grid-column: 1 / -1;
  margin: 0;
}
.planning-form label {
  margin: 0;
}
.planning-form :deep(input) {
  width: 100%;
}
.planning-actions {
  grid-column: 1 / -1;
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  padding-top: 8px;
}
.calendar-toolbar {
  display: flex;
  align-items: end;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.calendar-month {
  margin: 0;
}
.calendar-grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 6px;
  margin: 16px 0 22px;
}
.calendar-grid button {
  min-height: 76px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 10px;
  border: 1px solid var(--stroke);
  border-radius: 10px;
  color: var(--ink);
  background: var(--surface);
  cursor: pointer;
}
.calendar-grid button:hover {
  background: var(--blue-soft);
}
.calendar-grid button.chosen {
  background: var(--blue-selected);
  border-color: var(--action);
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
.weekday {
  text-align: center;
  color: var(--muted);
  font-size: 13px;
  font-weight: 600;
  padding: 6px;
}
.work-drawer {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  min-width: 0;
  gap: 16px;
}
.work-drawer-head h2 {
  margin: 8px 0 4px;
}
.work-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.work-rec {
  margin: 0;
  padding: 12px 14px;
  border-radius: 12px;
  background: var(--blue-soft);
  font-size: 14px;
}
.basis-compare {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}
.basis-box {
  padding: 12px 14px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
}
.basis-box strong {
  display: block;
  margin-top: 4px;
  font-size: 17px;
  color: var(--accent);
}
.work-meta-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  margin: 0;
}
.work-meta-grid > div {
  padding: 10px 12px;
  border: 1px solid var(--stroke);
  border-radius: 10px;
}
.work-meta-grid dt {
  font-size: 12px;
  color: var(--muted);
  margin-bottom: 2px;
}
.work-meta-grid dd {
  margin: 0;
  font-size: 14px;
}
.work-meta-grid .full-span {
  grid-column: 1 / -1;
}
.drawer-form {
  display: grid;
  gap: 12px;
  padding-top: 14px;
  border-top: 1px solid var(--stroke);
}
.drawer-form h3 {
  margin: 0;
}
.drawer-form label {
  margin: 0;
}
.drawer-form :deep(input),
.drawer-form :deep(textarea) {
  width: 100%;
}
.contractor-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: end;
  gap: 10px;
  margin-top: 4px;
}
.transition-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.muted {
  color: var(--muted);
  font-size: 13.5px;
}
@media (max-width: 1040px) {
  .ops-filter-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 700px) {
  .ops-filter-grid,
  .planning-form,
  .basis-compare,
  .work-meta-grid,
  .contractor-row {
    grid-template-columns: 1fr;
  }
  .calendar-grid button .calendar-count-full {
    display: none;
  }
  .calendar-grid button .calendar-count-compact {
    display: block;
    font-size: 12px;
  }
  .calendar-grid {
    gap: 3px;
  }
  .calendar-grid button {
    min-height: 60px;
    padding: 6px;
    font-size: 12px;
  }
  .work-row {
    align-items: flex-start;
    flex-direction: column;
    gap: 8px;
  }
  .work-row-meta {
    justify-content: flex-start;
  }
}
</style>
