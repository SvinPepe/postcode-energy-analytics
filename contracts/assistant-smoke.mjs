import assert from "node:assert/strict";
import { response } from "./validation.mjs";
const base = process.env.API_URL || "http://127.0.0.1:18081/api/v1";
async function login(name) {
  const r = await fetch(base + "/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      login: name,
      password: name.startsWith("USR-")
        ? process.env.ARCHIVE_DEMO_PASSWORD
        : process.env.DEMO_PASSWORD || "PostCode-demo1!",
    }),
  });
  assert.equal(r.status, 200);
  return (await r.json()).data.token;
}
const employee = await login("employee"),
  admin = await login("admin"),
  archived = await login("USR-OPERATIONS-47");
async function call(
  path,
  token,
  body,
  method = body ? "POST" : "GET",
  expected = 200,
) {
  const r = await fetch(base + path, {
    method,
    headers: {
      Authorization: "Bearer " + token,
      "Content-Type": "application/json",
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const value = await r.json();
  assert.equal(r.status, expected, JSON.stringify(value));
  return value;
}
const models = await call("/assistant/models", employee);
response("assistantModels", models);
assert.ok(models.some((m) => m.id === "local" && !m.remote));
assert.ok(!JSON.stringify(models).includes("key_env"));
const body = {
  model: "local",
  question: "Почему вырос расход и какие работы есть?",
};
const path = (b) =>
  "/branches/" + b + "/assistant?resource_id=water&period=2026-10";
const reply = await call(path("branch-b"), employee, body);
response("assistantAsk", reply);
assert.ok(reply.conversation_id);
const continued = await call(path("branch-b"), employee, {
  ...body,
  question: "А что проверить в первую очередь?",
  conversation_id: reply.conversation_id,
});
assert.equal(continued.conversation_id, reply.conversation_id);
await call(
  path("branch-b"),
  admin,
  { ...body, conversation_id: reply.conversation_id },
  "POST",
  409,
);
await call(
  "/assistant/conversations/" + reply.conversation_id,
  employee,
  undefined,
  "DELETE",
);
await call(
  path("branch-b"),
  employee,
  { ...body, conversation_id: reply.conversation_id },
  "POST",
  409,
);
assert.equal(reply.mode, "local");
assert.equal(reply.sources.length, 3);
const calc = reply.sources.find((s) => s.id === "calculation").data;
const direct = await call(
  "/branches/branch-b/calculation?resource_id=water&period=2026-10",
  employee,
);
assert.equal(calc.quantity, direct.quantity);
assert.equal(calc.cost_rub, direct.cost_rub);
assert.ok(!JSON.stringify(reply).includes("assignee"));
await call(path("branch-a"), employee, body, "POST", 403);
await call(
  path("branch-b"),
  employee,
  { ...body, branch_id: "branch-a" },
  "POST",
  400,
);
await call(
  path("branch-b"),
  employee,
  { ...body, model: "https://example.com" },
  "POST",
  400,
);
const actor = await call("/me", archived);
try {
  await call(
    "/admin/users/" + actor.user_id + "/branch-access",
    admin,
    { branch_ids: [] },
    "PUT",
  );
  await call(path("OPS-47-005"), archived, body, "POST", 403);
} finally {
  await call(
    "/admin/users/" + actor.user_id + "/branch-access",
    admin,
    { branch_ids: actor.branch_ids },
    "PUT",
  );
}
console.log(
  "Assistant: sources match calculation, privacy, strict inputs and live access revocation passed.",
);
