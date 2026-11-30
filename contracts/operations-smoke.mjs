import assert from "node:assert/strict";
import { response, request } from "./validation.mjs";

// Mutates data: use a disposable Compose project with ARCHIVE_DEMO_PASSWORD.
const base = process.env.API_URL || "http://127.0.0.1:18081/api/v1";
const tokens = {};
async function call(path, as, method = "GET", body, status = 200) {
  const r = await fetch(base + path, {
    method,
    headers: {
      "Content-Type": "application/json",
      ...(tokens[as] ? { Authorization: "Bearer " + tokens[as] } : {}),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const value = await r.json();
  assert.equal(r.status, status, `${method} ${path}: ${JSON.stringify(value)}`);
  return value;
}
for (const login of [
  "admin",
  "operations",
  "employee",
  "head",
  "manager",
  "USR-OPERATIONS-47",
]) {
  const session = await call("/login", null, "POST", {
    login,
    password: login.startsWith("USR-")
      ? process.env.ARCHIVE_DEMO_PASSWORD
      : process.env.DEMO_PASSWORD || "PostCode-demo1!",
  });
  tokens[login] = session.data.token;
}
const archived = (await call("/works", "admin")).filter((w) => w.external_id);
assert.equal(archived.length, 768);
response("works", archived);
assert.equal((await call("/contractors", "admin")).length, 12);
assert.ok((await call("/reminders", "admin")).length > 0);
const kind = "ops_smoke_kind";
if (!(await call("/catalog", "admin")).work_types.some((t) => t.id === kind))
  await call(
    "/admin/catalog/work_types",
    "admin",
    "POST",
    { id: kind, name: "Диагностика вентиляции" },
    201,
  );
assert.ok(
  (await call("/catalog", "head")).work_types.some((t) => t.id === kind),
);
const headPlan = await call(
  "/branches/branch-a/planned-works",
  "head",
  "POST",
  {
    title: "Проверка нового вида работ",
    work_type: kind,
    assignee: "",
    due_date: "2026-12-08",
    contractor_id: "",
  },
);
assert.equal(headPlan.status, "requested");
assert.equal(headPlan.work_type, kind);
const contractorPlan = await call(
  "/branches/OPS-47-005/planned-works",
  "USR-OPERATIONS-47",
  "POST",
  {
    title: "Проверка подрядчика",
    work_type: "maintenance",
    assignee: "Инженер",
    due_date: "2026-12-08",
    contractor_id: "CTR-47-maintenance",
  },
);
assert.equal(contractorPlan.contractor_id, "CTR-47-maintenance");
await call(
  "/branches/OPS-47-005/works/" + contractorPlan.work_id + "/contractor",
  "USR-OPERATIONS-47",
  "PUT",
  { contractor_id: "" },
);
const restoredContractor = await call(
  "/branches/OPS-47-005/works/" + contractorPlan.work_id + "/contractor",
  "USR-OPERATIONS-47",
  "PUT",
  { contractor_id: "CTR-47-maintenance" },
);
assert.equal(restoredContractor.contractor_id, "CTR-47-maintenance");
const body = {
  title: "Проверка вентиляции",
  work_type: "maintenance",
  assignee: "Дежурный инженер",
  due_date: "2026-12-03",
  contractor_id: "",
};
request("planWork", body);
await call("/branches/branch-a/planned-works", "employee", "POST", body, 403);
await call("/branches/branch-b/planned-works", "head", "POST", body, 403);
await call("/branches/branch-a/planned-works", "manager", "POST", body, 403);
await call(
  "/branches/branch-a/planned-works",
  "operations",
  "POST",
  { ...body, contractor_id: "CTR-47-maintenance" },
  400,
);
const planned = await call(
  "/branches/branch-a/planned-works",
  "operations",
  "POST",
  body,
);
response("planWork", planned);
assert.equal(planned.original_basis, null);
assert.equal(planned.current_calculation_ref, null);
const path = "/branches/branch-a/works/" + planned.work_id;
assert.equal(
  (await call("/reminders", "operations")).filter(
    (r) => r.work_id === planned.work_id,
  ).length,
  2,
);
await call(path, "operations", "PATCH", {
  assignee: "Дежурный инженер",
  due_date: "2026-12-09",
});
assert.deepEqual(
  (await call("/reminders", "operations"))
    .filter((r) => r.work_id === planned.work_id)
    .map((r) => r.scheduled_on),
  ["2026-12-06", "2026-12-09"],
);
await call(
  path + "/contractor",
  "operations",
  "PUT",
  { contractor_id: "CTR-47-maintenance" },
  400,
);
await call(path + "/contractor", "operations", "PUT", { contractor_id: "" });

await call(
  path + "/transition",
  "operations",
  "POST",
  {
    from_status: "assigned",
    status: "completed",
    result: "Нет перехода через выполнение",
  },
  400,
);
await call(
  path + "/transition",
  "head",
  "POST",
  { from_status: "assigned", status: "in_progress", result: "" },
  403,
);
await call(path + "/transition", "operations", "POST", {
  from_status: "assigned",
  status: "in_progress",
  result: "",
});
await call(
  path + "/transition",
  "operations",
  "POST",
  { from_status: "in_progress", status: "completed", result: "" },
  400,
);
const race = await Promise.all(
  ["completed", "cancelled"].map((status) =>
    fetch(base + path + "/transition", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: "Bearer " + tokens.operations,
      },
      body: JSON.stringify({
        from_status: "in_progress",
        status,
        result: "Проверено",
      }),
    }),
  ),
);
assert.deepEqual(race.map((r) => r.status).sort(), [200, 409]);
assert.equal(
  (await call("/reminders", "operations")).filter(
    (r) => r.work_id === planned.work_id,
  ).length,
  0,
);
await call(
  path,
  "operations",
  "PATCH",
  { assignee: "Повтор", due_date: "2026-12-05" },
  404,
);
const archiveWork = archived.find((w) => w.branch_id === "OPS-47-005");
const actor = await call("/me", "USR-OPERATIONS-47");
try {
  await call(
    "/admin/users/" + actor.user_id + "/branch-access",
    "admin",
    "PUT",
    { branch_ids: [] },
  );
  for (const path of ["/works", "/reminders", "/contractors"])
    assert.deepEqual(await call(path, "USR-OPERATIONS-47"), []);
  await call(
    "/branches/OPS-47-005/works/" + archiveWork.work_id,
    "USR-OPERATIONS-47",
    "GET",
    undefined,
    403,
  );
} finally {
  await call(
    "/admin/users/" + actor.user_id + "/branch-access",
    "admin",
    "PUT",
    { branch_ids: actor.branch_ids },
  );
}
console.log(
  "Operations: archive, planning, scope, lifecycle race and access revocation passed.",
);
