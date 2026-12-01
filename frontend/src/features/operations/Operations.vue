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
import { api, branchPath, formatTextNumbers, number, unitLabel } from "../../api";
import { ariaSortState, buildVisiblePages, nextSortState, sortGlyphFor } from "../../tableUtils";
import { operationsPermission, restoreOperationsView } from "./viewState";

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
const scopeKey = "energy.operations.scope." + props.scopeId;
const viewKey = "energy.operations.view." + props.scopeId;
const permission = computed(() => operationsPermission(props.role, props.branches));
let savedView = null, legacyScope = props.branch;
try {
  if (props.scopeId) {
    savedView = JSON.parse(sessionStorage.getItem(viewKey) || "null");
    legacyScope = sessionStorage.getItem(scopeKey) ?? props.branch;
  }
} catch { /* An unavailable or malformed session must not block the journal. */ }
const initial = restoreOperationsView(savedView, {
  role: props.role, branches: props.branches, branch: legacyScope,
  month: new Intl.DateTimeFormat("en-CA", { timeZone: "Europe/Moscow" }).format(new Date()).slice(0, 7),
});
const toast = useToast();
const works = ref([]),
  hasLoaded = ref(false),
  reminders = ref([]),
  contractors = ref([]),
  error = ref(""),
  busy = ref(false),
  selected = ref(null),
  forms = ref({}),
  current = ref({});
const scope = ref(initial.scope),
  status = ref(initial.status),
  query = ref(initial.query),
  view = ref(initial.view),
  month = ref(initial.month),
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
  { branch_id: "__all__", name: "Все доступные объекты" },
  ...(props.branches || []),
]);
const statusOptions = computed(() => [
  { value: "__all__", label: "Все статусы" },
  { value: "overdue", label: "Просроченные" },
  { value: "active", label: "Активные (в работе и ожидают)" },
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
const pickedDay = ref(initial.pickedDay);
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
const isLocalType = (workType) => workType === "cleaning" || workType === "inspection";
const isLocalWork = (w) => {
  if (w?.execution_scope) return w.execution_scope === "branch";
  return isLocalType(w?.work_type) && !w.alert_id && !w.original_basis?.alert_id && !w.contractor_id;
};
const canAssignWork = (w) =>
  props.role === "operations" || (props.role === "branch_manager" && isLocalWork(w));
const canTransitionWork = (w) => {
  if (!w || ["completed", "cancelled"].includes(w.status)) return false;
  if (props.role === "operations") return true;
  if (props.role !== "branch_manager") return false;
  if (isLocalWork(w)) return true;
  return Boolean(w.alert_id) && ["assigned", "in_progress"].includes(w.status);
};
const canCancelWork = (w) =>
  props.role === "operations" || (props.role === "branch_manager" && isLocalWork(w));
const canPlanAssign = computed(
  () =>
    props.role === "operations" ||
    (props.role === "branch_manager" && isLocalType(plan.value.work_type) && !plan.value.contractor_id),
);
const branchName = (id) =>
  props.branches?.find((b) => b.branch_id === id)?.name || id;
const branchAddress = (id) =>
  props.branches?.find((b) => b.branch_id === id)?.address || "";
const workTypeName = (code) =>
  workTypeOptions.value.find((t) => t.work_type === code)?.name || "";
const contractorName = (id) =>
  contractors.value.find((c) => c.contractor_id === id)?.name || "";

const baseWorks = computed(() => {
  const term = query.value.trim().toLowerCase();
  return works.value.filter(
    (w) =>
      (!scope.value || w.branch_id === scope.value) &&
      (!term ||
        `${w.title || "Проверка расхода"} ${branchName(w.branch_id)} ${branchAddress(w.branch_id)} ${w.assignee || ""} ${contractorName(w.contractor_id)} ${workTypeName(w.work_type)}`
          .toLowerCase()
          .includes(term)),
  );
});

const statusPills = computed(() => {
  const list = baseWorks.value;
  return [
    { value: "", label: "Все", count: list.length },
    { value: "overdue", label: "Просроченные", count: list.filter(overdue).length, tone: "danger" },
    { value: "active", label: "Активные", count: list.filter((w) => !["completed", "cancelled"].includes(w.status)).length },
    { value: "requested", label: "Ожидают", count: list.filter((w) => w.status === "requested").length },
    { value: "assigned", label: "Назначенные", count: list.filter((w) => w.status === "assigned").length },
    { value: "in_progress", label: "В работе", count: list.filter((w) => w.status === "in_progress").length },
    { value: "completed", label: "Завершённые", count: list.filter((w) => w.status === "completed").length },
  ];
});

const filtered = computed(() =>
  baseWorks.value.filter(
    (w) =>
      !status.value ||
      (status.value === "overdue"
        ? overdue(w)
        : status.value === "active"
          ? !["completed", "cancelled"].includes(w.status)
          : w.status === status.value),
  ),
);

const sortKey = ref(initial.sortKey);
const sortDir = ref(initial.sortDir);
const page = ref(initial.page);
const pageSize = 15;

const statusOrder = { in_progress: 0, assigned: 1, requested: 2, completed: 3, cancelled: 4 };
function urgencyBucket(w) {
  if (overdue(w)) return 0;
  if (!["completed", "cancelled"].includes(w.status)) return 1;
  return w.status === "completed" ? 2 : 3;
}

const sortedJournal = computed(() => {
  const key = sortKey.value;
  const dir = sortDir.value === "asc" ? 1 : -1;
  return [...filtered.value].sort((a, b) => {
    if (key === "urgency") {
      const ba = urgencyBucket(a);
      const bb = urgencyBucket(b);
      if (ba !== bb) return ba - bb;
      const da = a.due_date || "9999-12-31";
      const db = b.due_date || "9999-12-31";
      if (da !== db) return ba >= 2 ? db.localeCompare(da) : da.localeCompare(db);
      return (statusOrder[a.status] ?? 9) - (statusOrder[b.status] ?? 9) || branchName(a.branch_id).localeCompare(branchName(b.branch_id), "ru");
    }
    if (key === "title") {
      return (a.title || "Проверка расхода").localeCompare(b.title || "Проверка расхода", "ru") * dir;
    }
    if (key === "branch") {
      return branchName(a.branch_id).localeCompare(branchName(b.branch_id), "ru") * dir;
    }
    if (key === "assignee") {
      const aa = a.assignee || contractorName(a.contractor_id) || "яяя";
      const ab = b.assignee || contractorName(b.contractor_id) || "яяя";
      return aa.localeCompare(ab, "ru") * dir;
    }
    if (key === "status") {
      return ((statusOrder[a.status] ?? 9) - (statusOrder[b.status] ?? 9)) * dir || (a.due_date || "").localeCompare(b.due_date || "");
    }
    if (key === "due_date") {
      if (!a.due_date || !b.due_date) return (!a.due_date ? 1 : 0) - (!b.due_date ? 1 : 0);
      return a.due_date.localeCompare(b.due_date) * dir;
    }
    return 0;
  });
});

const pageCount = computed(() =>
  Math.max(1, Math.ceil(sortedJournal.value.length / pageSize)),
);
const pageWorks = computed(() =>
  sortedJournal.value.slice((page.value - 1) * pageSize, page.value * pageSize),
);
const pageRangeText = computed(() => {
  if (!sortedJournal.value.length) return "0 из 0";
  const start = (page.value - 1) * pageSize + 1;
  const end = Math.min(page.value * pageSize, sortedJournal.value.length);
  return `${start}–${end} из ${sortedJournal.value.length}`;
});
const visiblePages = computed(() => buildVisiblePages(page.value, pageCount.value));

function toggleSort(key) {
  const next = nextSortState(sortKey.value, sortDir.value, key, ["title", "branch", "assignee", "status", "due_date"]);
  sortKey.value = next.key;
  sortDir.value = next.dir;
  page.value = 1;
}
function resetSort() {
  sortKey.value = "urgency";
  sortDir.value = "asc";
  page.value = 1;
}
const ariaSortFor = (key) => ariaSortState(sortKey.value, sortDir.value, key);
const sortGlyph = (key) => sortGlyphFor(sortKey.value, sortDir.value, key);

const filteredReminders = computed(() => {
  const ids = new Set(filtered.value.map((w) => w.work_id));
  return reminders.value.filter((r) => ids.has(r.work_id));
});
watch([scope, status, query, sortKey, sortDir], () => {
  page.value = 1;
});
watch(pageCount, (next) => {
  if (page.value > next) page.value = next;
});
watch([scope, status, query, view, month, pickedDay, sortKey, sortDir, page], () => {
  if (!props.scopeId) return;
  try {
    sessionStorage.setItem(scopeKey, scope.value);
    sessionStorage.setItem(viewKey, JSON.stringify({
      version: 1, permission: permission.value, scope: scope.value,
      status: status.value, query: query.value, view: view.value,
      month: month.value, pickedDay: pickedDay.value,
      sortKey: sortKey.value, sortDir: sortDir.value, page: page.value,
    }));
  } catch { /* View persistence is optional; the server remains authoritative. */ }
});
watch(permission, () => {
  status.value = "";
  query.value = "";
  view.value = "journal";
  pickedDay.value = "";
  resetSort();
  if (scope.value && !props.branches?.some(b => b.branch_id === scope.value)) scope.value = "";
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
  hasLoaded.value = true;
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
  view.value = "journal";
  page.value = 1;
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
      <div class="filter-field">
        <span class="filter-label">Область просмотра</span>
        <Select
          v-model="scopeSelect"
          :options="scopeOptions"
          optionLabel="name"
          optionValue="branch_id"
          filter
          :filterFields="['name', 'branch_id', 'address']"
          filterPlaceholder="Найти объект или адрес"
          aria-label="Область просмотра"
          @change="selected = null; plan.contractor_id = ''"
        />
      </div>
      <div class="filter-field">
        <span class="filter-label">Статус</span>
        <Select
          v-model="statusSelect"
          :options="statusOptions"
          optionLabel="label"
          optionValue="value"
          aria-label="Статус"
        />
      </div>
      <label>
        Поиск
        <InputText v-model="query" placeholder="Работа, объект, адрес, исполнитель" />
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
      Выберите конкретный объект в «Области просмотра», чтобы запланировать работу.
    </p>
  </section>

  <div v-if="hasLoaded && (filtered.length || activeCount || lateWorks.length)" class="kpi-grid ops-counts">
    <div class="kpi-card">
      <small><span class="ops-desktop-label">Работ по фильтру</span><span class="ops-mobile-label">По фильтру</span></small>
      <strong>{{ filtered.length }}</strong>
    </div>
    <div class="kpi-card">
      <small><span class="ops-desktop-label">Активные (в работе и ожидают)</span><span class="ops-mobile-label">Активных</span></small>
      <strong>{{ activeCount }}</strong>
    </div>
    <div class="kpi-card" :class="{ 'kpi-danger': lateWorks.length > 0 }">
      <small><span class="ops-desktop-label">Просроченные работы</span><span class="ops-mobile-label">Просрочено</span></small>
      <strong>{{ lateWorks.length }}</strong>
    </div>
  </div>

  <p v-else-if="hasLoaded && !error" class="muted" role="status">
    По текущим фильтрам работ нет. Активных и просроченных: 0.
  </p>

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
          <div class="journal-bar">
            <div class="journal-chips" role="group" aria-label="Быстрый фильтр по статусам">
              <button
                v-for="pill in statusPills"
                :key="pill.value || 'all'"
                type="button"
                class="journal-chip"
                :class="{ active: status === pill.value, danger: pill.tone === 'danger' && pill.count > 0 }"
                :aria-pressed="status === pill.value"
                @click="status = pill.value"
              >
                <span>{{ pill.label }}</span>
                <small>{{ pill.count }}</small>
              </button>
            </div>
            <div class="journal-meta-actions">
              <button
                v-if="sortKey !== 'urgency'"
                type="button"
                class="quiet-button"
                @click="resetSort"
              >
                Сортировать по срочности
              </button>
              <span class="muted">
                {{ sortKey === 'urgency' ? 'Сначала просроченные и ближайшие' : 'Сортировка по столбцу' }}
              </span>
            </div>
          </div>

          <p v-if="!sortedJournal.length" class="muted">
            Работ по выбранным фильтрам нет. Измените объект, статус или поиск.
          </p>
          <div v-else class="ops-table-wrap" tabindex="0" aria-label="Журнал работ">
            <table class="ops-table">
              <thead>
                <tr>
                  <th scope="col" class="rank-col">#</th>
                  <th scope="col" :aria-sort="ariaSortFor('title')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'title' }" @click="toggleSort('title')">
                      <span>Работа</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('title') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('branch')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'branch' }" @click="toggleSort('branch')">
                      <span>Объект</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('branch') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('assignee')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'assignee' }" @click="toggleSort('assignee')">
                      <span>Исполнитель</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('assignee') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('status')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'status' }" @click="toggleSort('status')">
                      <span>Статус</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('status') }}</span>
                    </button>
                  </th>
                  <th scope="col" :aria-sort="ariaSortFor('due_date')">
                    <button type="button" class="th-sort-btn" :class="{ active: sortKey === 'due_date' }" @click="toggleSort('due_date')">
                      <span>Срок</span>
                      <span class="sort-glyph" aria-hidden="true">{{ sortGlyph('due_date') }}</span>
                    </button>
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(w, idx) in pageWorks"
                  :key="w.work_id"
                  class="ops-table-row"
                  :class="{ selected: selected?.work_id === w.work_id, overdue: overdue(w) }"
                  @click="open(w)"
                >
                  <td class="rank-col">{{ (page - 1) * pageSize + idx + 1 }}</td>
                  <td class="ops-title-col">
                    <button type="button" class="ops-link" @click.stop="open(w)">
                      {{ w.title || "Проверка расхода" }}
                    </button>
                    <small v-if="workTypeName(w.work_type) || isLocalWork(w)" class="ops-sub">
                      {{ workTypeName(w.work_type) }}<template v-if="workTypeName(w.work_type) && isLocalWork(w)"> · </template><template v-if="isLocalWork(w)">силами сотрудников объекта</template>
                    </small>
                  </td>
                  <td class="ops-branch-col">
                    <strong>{{ branchName(w.branch_id) }}</strong>
                    <small v-if="branchAddress(w.branch_id)" class="ops-sub">{{ branchAddress(w.branch_id) }}</small>
                  </td>
                  <td class="ops-assignee-col">
                    <span v-if="w.assignee || contractorName(w.contractor_id)">
                      {{ w.assignee || contractorName(w.contractor_id) }}
                    </span>
                    <span v-else class="muted">Не назначен</span>
                    <small v-if="w.assignee && contractorName(w.contractor_id)" class="ops-sub">
                      {{ contractorName(w.contractor_id) }}
                    </small>
                  </td>
                  <td>
                    <div class="ops-status-tags">
                      <Tag :value="names[w.status] || w.status" :severity="statusSeverities[w.status] || 'info'" />
                      <Tag v-if="overdue(w)" value="Просрочено" severity="danger" />
                    </div>
                  </td>
                  <td>
                    <span class="work-date" :class="{ late: overdue(w) }">
                      {{ dateLabel(w.due_date) }}
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <div v-if="sortedJournal.length" class="ops-mobile-sort">
            <label>
              Сортировка
              <select v-model="sortKey" @change="sortDir = 'asc'">
                <option value="urgency">По срочности</option>
                <option value="title">По названию</option>
                <option value="branch">По объекту</option>
                <option value="assignee">По исполнителю</option>
                <option value="status">По статусу</option>
                <option value="due_date">По сроку</option>
              </select>
            </label>
            <button
              v-if="sortKey !== 'urgency'"
              type="button"
              class="quiet-button"
              :aria-label="sortDir === 'asc' ? 'Сортировать по убыванию' : 'Сортировать по возрастанию'"
              :title="sortDir === 'asc' ? 'Сортировать по убыванию' : 'Сортировать по возрастанию'"
              @click="toggleSort(sortKey)"
            ><span aria-hidden="true">{{ sortDir === 'asc' ? '↑' : '↓' }}</span></button>
          </div>
          <ul v-if="sortedJournal.length" class="ops-mobile-list" aria-label="Журнал работ">
            <li v-for="w in pageWorks" :key="w.work_id">
              <button
                type="button"
                class="ops-mobile-card"
                :class="{ selected: selected?.work_id === w.work_id, overdue: overdue(w) }"
                @click="open(w)"
              >
                <span class="ops-mobile-heading">
                  <strong>{{ w.title || 'Проверка расхода' }}</strong>
                  <Tag :value="names[w.status] || w.status" :severity="statusSeverities[w.status] || 'info'" />
                </span>
                <span v-if="workTypeName(w.work_type) || isLocalWork(w)" class="ops-sub">
                  {{ workTypeName(w.work_type) }}<template v-if="workTypeName(w.work_type) && isLocalWork(w)"> — </template><template v-if="isLocalWork(w)">силами сотрудников объекта</template>
                </span>
                <span>{{ branchName(w.branch_id) }}</span>
                <span v-if="branchAddress(w.branch_id)" class="ops-sub">{{ branchAddress(w.branch_id) }}</span>
                <span class="ops-mobile-meta">
                  <span class="work-date" :class="{ late: overdue(w) }">Срок: {{ dateLabel(w.due_date) }}</span>
                  <Tag v-if="overdue(w)" value="Просрочено" severity="danger" />
                </span>
                <span class="ops-sub">Исполнитель: {{ w.assignee || contractorName(w.contractor_id) || 'Не назначен' }}</span>
                <span v-if="w.assignee && contractorName(w.contractor_id)" class="ops-sub">Подрядчик: {{ contractorName(w.contractor_id) }}</span>
              </button>
            </li>
          </ul>

          <div v-if="sortedJournal.length" class="ops-pagination">
            <small class="muted">Показано {{ pageRangeText }}</small>
            <div v-if="pageCount > 1" class="pagination-controls" role="navigation" aria-label="Страницы журнала">
              <Button
                label="Назад"
                severity="secondary"
                outlined
                size="small"
                :disabled="page <= 1"
                @click="page = Math.max(1, page - 1)"
              />
              <template v-for="(item, idx) in visiblePages" :key="`${item}:${idx}`">
                <span v-if="item === '...'" class="page-ellipsis" aria-hidden="true">…</span>
                <button
                  v-else
                  type="button"
                  class="page-num-btn"
                  :class="{ active: item === page }"
                  :aria-current="item === page ? 'page' : undefined"
                  @click="page = item"
                >
                  {{ item }}
                </button>
              </template>
              <Button
                label="Вперёд"
                severity="secondary"
                outlined
                size="small"
                :disabled="page >= pageCount"
                @click="page = Math.min(pageCount, page + 1)"
              />
            </div>
          </div>
        </TabPanel>

        <TabPanel value="calendar" class="ops-tab-panel">
          <div class="calendar-toolbar">
            <label class="calendar-month">Месяц
              <div class="calendar-month-stepper">
                <Button
                  type="button"
                  label="←"
                  severity="secondary"
                  outlined
                  size="small"
                  aria-label="Предыдущий месяц"
                  @click="moveMonth(-1)"
                />
                <input type="month" v-model="month" aria-label="Месяц календаря" />
                <Button
                  type="button"
                  label="→"
                  severity="secondary"
                  outlined
                  size="small"
                  aria-label="Следующий месяц"
                  @click="moveMonth(1)"
                />
              </div>
            </label>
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
      <label v-if="canPlanAssign">
        Исполнитель
        <InputText
          v-model="plan.assignee"
          list="operation-assignees"
          maxlength="200"
          placeholder="Имя сотрудника или бригады"
        />
      </label>
      <p v-if="canPlanAssign" class="muted full-span">
        {{
          role === 'operations'
            ? 'Укажите сотрудника или бригаду. Назначение не выдаёт доступ к сайту.'
            : 'Локальная работа объекта: можно сразу назначить сотрудника и выполнить без службы эксплуатации.'
        }}
      </p>
      <p v-else-if="role === 'branch_manager'" class="muted full-span">
        Инженерные и подрядные работы распределяет служба эксплуатации.
      </p>
      <label>Срок<input type="date" v-model="plan.due_date" required /></label>
      <label v-if="role === 'operations'">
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
          <Tag :value="isLocalWork(selected) ? 'Сотрудники объекта' : 'Служба эксплуатации'" :severity="isLocalWork(selected) ? 'secondary' : 'info'" />
          <Tag v-if="overdue(selected)" value="Просрочено" severity="danger" />
        </div>
        <h2>{{ selected.title || "Проверка расхода" }}</h2>
        <small>{{ branchName(selected.branch_id) }}</small>
      </div>

      <p v-if="selected.original_basis?.recommendation" class="work-rec">
        {{ formatTextNumbers(selected.original_basis.recommendation) }}
      </p>

      <div v-if="selected.current_calculation_ref?.resource_id" class="basis-compare">
        <div class="basis-box">
          <small>Основание при запросе ({{ selected.original_basis?.period }})</small>
          <strong>
            {{ number(selected.original_basis.actual_quantity) }}
            {{ unitLabel(selected.original_basis.unit, selected.current_calculation_ref?.resource_id) }}
          </strong>
        </div>
        <div class="basis-box">
          <small>Текущий расчёт ({{ selected.current_calculation_ref.period }})</small>
          <strong>
            {{
              current[selected.work_id]?.unavailable
                ? "Расчёт недоступен"
                : `${number(current[selected.work_id]?.quantity)} ${unitLabel(current[selected.work_id]?.unit, selected.current_calculation_ref?.resource_id)}`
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

      <template v-if="canAssignWork(selected)">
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

          <div v-if="role === 'operations'" class="contractor-row">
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
          v-if="canTransitionWork(selected)"
          class="drawer-form"
        >
          <h3>Ход выполнения</h3>
          <label>
            {{ canCancelWork(selected) ? 'Результат или причина отмены' : 'Результат работы' }}
            <Textarea
              v-model="forms[selected.work_id].result"
              :aria-describedby="!forms[selected.work_id].result.trim() ? 'work-result-hint' : undefined"
              rows="3"
              maxlength="4000"
              autoResize
            />
          </label>
          <p v-if="!forms[selected.work_id].result.trim()" id="work-result-hint" class="muted result-hint" role="status">
            {{ canCancelWork(selected) ? 'Для завершения укажите результат работы, для отмены — причину.' : 'Для завершения укажите результат работы.' }}
          </p>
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
              v-if="canCancelWork(selected)"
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
.ops-mobile-label,
.ops-mobile-list,
.ops-mobile-sort {
  display: none;
}
.result-hint {
  margin: 0;
  font-size: 13px;
}
.ops-filter-grid {
  display: grid;
  grid-template-columns: minmax(190px, 1.3fr) minmax(160px, 1fr) minmax(190px, 1.2fr) auto;
  align-items: end;
  gap: 12px 14px;
}
.ops-filter-grid label,
.filter-field {
  display: grid;
  gap: 6px;
  margin: 0;
  min-width: 0;
}
.filter-label {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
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
.journal-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 14px;
  margin-bottom: 12px;
}
.journal-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.journal-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 11px;
  border: 1px solid var(--control-stroke);
  border-radius: 999px;
  background: var(--surface);
  color: var(--ink);
  font: inherit;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: all .15s ease;
}
.journal-chip:hover {
  border-color: #93a9ff;
  background: var(--blue-soft);
}
.journal-chip.active {
  border-color: var(--action);
  background: var(--blue-selected);
  color: var(--accent);
}
.journal-chip.danger {
  border-color: #f3b8b5;
  color: var(--danger-ink);
}
.journal-chip.danger.active {
  background: var(--danger-bg);
  border-color: var(--danger-ink);
}
.journal-chip small {
  display: inline;
  font-size: 11.5px;
  color: inherit;
  opacity: 0.78;
}
.journal-meta-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.ops-table-wrap {
  max-width: 100%;
  overflow-x: auto;
}
.ops-table {
  width: 100%;
  min-width: 720px;
  font-variant-numeric: tabular-nums;
}
.ops-table th,
.ops-table td {
  padding: 11px 10px;
  vertical-align: middle;
}
.ops-table thead th {
  background: var(--surface-soft);
  position: sticky;
  top: 0;
  z-index: 1;
}
.rank-col {
  width: 42px;
  text-align: center;
  color: var(--muted);
  font-size: 12.5px;
}
.th-sort-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  width: 100%;
  padding: 2px 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 12px;
  text-align: left;
  cursor: pointer;
}
.th-sort-btn:hover,
.th-sort-btn.active {
  color: var(--accent);
}
.sort-glyph {
  flex: 0 0 auto;
  font-size: 11px;
  opacity: 0.72;
}
.th-sort-btn.active .sort-glyph {
  opacity: 1;
}
.ops-table-row {
  cursor: pointer;
  transition: background .15s ease;
}
.ops-table-row:hover td {
  background: var(--surface-soft);
}
.ops-table-row.selected td {
  background: var(--blue-soft);
}
.ops-table-row.overdue td:first-child {
  box-shadow: inset 3px 0 0 var(--danger-ink);
}
.ops-title-col {
  min-width: 190px;
  max-width: 260px;
}
.ops-branch-col {
  min-width: 185px;
  max-width: 250px;
}
.ops-branch-col strong {
  display: block;
  font-size: 13.5px;
  font-weight: 600;
}
.ops-assignee-col {
  min-width: 145px;
  font-size: 13px;
}
.ops-link {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--accent);
  font: inherit;
  font-size: 13.5px;
  font-weight: 650;
  text-align: left;
  cursor: pointer;
}
.ops-link:hover {
  text-decoration: underline;
}
.ops-sub {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.35;
  color: var(--muted);
  white-space: normal;
  overflow-wrap: break-word;
}
.ops-status-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}
.ops-pagination {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 14px;
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--stroke);
}
.pagination-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}
.page-num-btn {
  min-width: 30px;
  height: 30px;
  padding: 0 8px;
  border: 1px solid var(--control-stroke);
  border-radius: 8px;
  background: var(--surface);
  color: var(--ink);
  font: inherit;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.page-num-btn:hover {
  border-color: #93a9ff;
  background: var(--blue-soft);
}
.page-num-btn.active {
  border-color: var(--action);
  background: var(--action);
  color: #fff;
}
.page-ellipsis {
  padding: 0 4px;
  color: var(--muted);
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
  justify-content: flex-start;
  gap: 12px;
  flex-wrap: wrap;
}
.calendar-month {
  margin: 0;
  min-width: 0;
  width: min(100%, 280px);
}
.calendar-month-stepper {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: 6px;
  align-items: center;
}
.calendar-month-stepper input {
  min-width: 0;
  width: 100%;
}
.calendar-month-stepper :deep(.p-button) {
  min-width: 36px;
  height: 40px;
  padding: 0 10px;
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
  .ops-desktop-label,
  .ops-table-wrap,
  .journal-meta-actions {
    display: none;
  }
  .ops-mobile-label {
    display: inline;
  }
  .ops-counts {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 16px;
    margin: 12px 0;
  }
  .ops-counts .kpi-card {
    display: flex;
    align-items: baseline;
    gap: 6px;
    padding: 4px 0;
    border: 0;
    border-radius: 0;
    background: none;
  }
  .ops-counts .kpi-card small {
    font-size: 12px;
  }
  .ops-counts .kpi-card strong {
    margin: 0;
    font-size: 17px;
  }
  .ops-mobile-sort {
    display: flex;
    align-items: end;
    gap: 8px;
    margin-bottom: 12px;
  }
  .ops-mobile-sort label {
    display: grid;
    flex: 1;
    gap: 6px;
    font-size: 13px;
    min-width: 0;
  }
  .ops-mobile-sort select,
  .ops-mobile-sort button {
    min-height: 44px;
  }
  .ops-mobile-sort select {
    width: 100%;
    font: inherit;
  }
  .ops-mobile-sort button {
    min-width: 44px;
  }
  .ops-mobile-list {
    display: grid;
    gap: 10px;
    padding: 0;
    margin: 0;
    list-style: none;
  }
  .ops-mobile-card {
    display: grid;
    width: 100%;
    gap: 6px;
    padding: 14px;
    border: 1px solid var(--stroke);
    border-left-width: 3px;
    border-radius: 10px;
    background: var(--surface);
    color: var(--ink);
    font: inherit;
    font-size: 13px;
    text-align: left;
    overflow-wrap: anywhere;
    cursor: pointer;
  }
  .ops-mobile-card.overdue {
    border-left-color: var(--danger-ink);
  }
  .ops-mobile-card.selected {
    border-color: var(--accent);
    background: var(--blue-soft);
  }
  .ops-mobile-heading,
  .ops-mobile-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: start;
    justify-content: space-between;
    gap: 6px 10px;
  }
  .ops-mobile-heading strong {
    flex: 1 1 140px;
    font-size: 14px;
    color: var(--accent);
  }
  .ops-mobile-card .ops-sub {
    margin: 0;
  }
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
