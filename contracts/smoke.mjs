import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { operations, request, response, example } from './validation.mjs'

// The workflow creates a work order. Run it against a disposable Compose project.
const base = process.env.API_URL || 'http://127.0.0.1:8080/api/v1'
const tokens = {}
async function call(id, { as, branch, work, body, period, query, status = 200 } = {}) {
  const op = operations.get(id)
  const url = new URL(
    base + op.path.replace('{branch}', branch).replace('{work}', work),
  )
  if (period) {
    url.searchParams.set('resource_id', 'water')
    url.searchParams.set('period', period)
  }
  for (const [key, value] of Object.entries(query || {}))
    url.searchParams.set(key, value)
  const csv = id === 'importReadings'
  if (body !== undefined && !csv) request(id, body)
  const headers = as ? { Authorization: 'Bearer ' + tokens[as] } : {}
  if (body !== undefined)
    headers['Content-Type'] = csv ? 'text/csv' : 'application/json'
  const res = await fetch(url, {
    method: op.method,
    headers,
    body: csv ? body : JSON.stringify(body),
  })
  const data = await res.json()
  assert.equal(
    res.status,
    status,
    op.method +
      ' ' +
      url.pathname +
      ' ' +
      JSON.stringify(id === 'login' ? 'login' : data),
  )
  if (op.responses[status]?.content) response(id, data, status)
  return data
}
const roles = {
  employee: 'employee',
  head: 'branch_manager',
  manager: 'regional_manager',
  operations: 'operations',
  admin: 'admin',
}
await call('me', { status: 401 })
await call('login', {
  body: { login: 'manager', password: 'wrong' },
  status: 422,
})
for (const [login, role] of Object.entries(roles)) {
  const session = await call('login', {
    body: { login, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' },
  })
  tokens[login] = session.data.token
  const me = await call('me', { as: login })
  assert.equal(me.role, role)
  const listed = await call('branches', { as: login })
  assert.deepEqual(
    listed.map((b) => b.branch_id),
    me.branch_ids,
  )
  if (login === 'admin') {
    const archive = listed.filter((item) => !['branch-a', 'branch-b'].includes(item.branch_id))
    assert.equal(archive.length, 36)
    assert.equal(new Set(me.branch_ids).size, 38)
    assert.deepEqual([...new Set(archive.map((item) => item.region_id))].sort(), ['23', '24', '47'])
    assert.ok(me.branch_ids.includes('branch-a') && me.branch_ids.includes('branch-b'))
    continue
  }
  assert.deepEqual(
    me.branch_ids,
    login === 'employee'
      ? ['branch-b']
      : login === 'head'
        ? ['branch-a']
        : ['branch-a', 'branch-b'],
  )
}
await call('branch', { as: 'admin', branch: 'missing-branch', status: 404 })
for (const card of await example('branch-cards')) {
  assert.deepEqual(await call('branch', { as: 'admin', branch: card.branch_id }), card)
}
const adminBranches = await call('branches', { as: 'admin' })
for (const query of [{ region_id: '47' }, { type_id: 'district' }, { region_id: '47', type_id: 'district' }]) {
  const expected = adminBranches.filter((b) =>
    (!query.region_id || b.region_id === query.region_id) && (!query.type_id || b.type_id === query.type_id),
  )
  assert.ok(expected.some((b) => b.branch_id === 'OPS-47-005'))
  assert.deepEqual(await call('branches', { as: 'admin', query }), expected)
}
const demoBranches = await call('branches', { as: 'admin', query: { region_id: '77' } })
assert.deepEqual(demoBranches.map((b) => b.branch_id), ['branch-a', 'branch-b'])
const demoB = await call('branch', { as: 'employee', branch: 'branch-b' })
assert.equal(demoB.region_id, '77')
assert.deepEqual(demoB.opening_hours, [])
assert.deepEqual(demoB.equipment, [])
assert.deepEqual(await call('branches', { as: 'employee', query: { region_id: '47' } }), [])
assert.deepEqual(await call('branches', { as: 'admin', query: { region_id: '77', type_id: 'district' } }), [])
await call('branch', { as: 'employee', branch: 'OPS-47-005', status: 403 })
const archivePassword = process.env.ARCHIVE_DEMO_PASSWORD
if (process.argv.includes('--archive-disabled')) {
  await call('login', {
    body: { login: 'USR-ADMIN', password: 'disabled-account-check' },
    status: 401,
  })
} else if (archivePassword) {
  const archiveRoles = [
    ['USR-BRANCH_EMPLOYEE-OPS-47-005', 'employee', 1],
    ['USR-BRANCH_MANAGER-OPS-47-005', 'branch_manager', 1],
    ['USR-REGIONAL_MANAGER-47', 'regional_manager', 12],
    ['USR-OPERATIONS-47', 'operations', 12],
    ['USR-ADMIN', 'admin', 36],
  ]
  for (const [login, role, count] of archiveRoles) {
    const session = await call('login', {
      body: { login, password: archivePassword },
    })
    tokens[login] = session.data.token
    const me = await call('me', { as: login })
    assert.equal(me.role, role)
    const listed = await call('branches', { as: login })
    assert.equal(listed.length, count)
    assert.deepEqual(listed.map((branch) => branch.branch_id), me.branch_ids)
    assert.ok(me.branch_ids.includes('OPS-47-005'))
    if (role !== 'admin')
      assert.ok(listed.every((branch) => branch.region_id === '47'))
    await call('branch', { as: login, branch: 'branch-a', status: 403 })
  }
  await call('branch', {
    as: 'USR-BRANCH_EMPLOYEE-OPS-47-005',
    branch: 'OPS-47-004',
    status: 403,
  })
  await call('branch', { as: 'USR-ADMIN', branch: 'missing-branch', status: 403 })
  console.log('Пять архивных ролей и ограничения доступа прошли проверку.')
}
const b = { as: 'manager', branch: 'branch-b' },
  oct = { ...b, period: '2026-10' }
for (const id of ['branch', 'calculation', 'alerts', 'works'])
  await call(id, {
    as: 'employee',
    branch: 'branch-a',
    period: '2026-10',
    status: 403,
  })
const recorded = await example('reading'),
  payload = await example('work-request')
for (const [id, as, body] of [
  ['requestWork', 'employee', payload],
  ['recordReading', 'manager', recorded],
  ['assignWork', 'manager', await example('assignment')],
]) {
  await call(id, {
    as,
    branch: 'branch-b',
    work: '00000000-0000-4000-8000-000000000001',
    body,
    status: 403,
  })
}
for (const expected of await example('water-calculations')) {
  const live = await call('calculation', {
    as: 'manager',
    branch: expected.branch_id,
    period: expected.period,
  })
  assert.deepEqual(
    { ...live, calculation_id: expected.calculation_id },
    expected,
  )
}
const cards = await call('alerts', oct)
assert.equal(cards.length, 1)
const [gold] = await example('alerts')
assert.deepEqual({ ...cards[0], calculation_id: gold.calculation_id }, gold)
const catalog = await call('catalog', { as: 'employee' })
assert.deepEqual(catalog.resources.map((r) => r.resource_id), ['EL', 'GAS', 'HEAT', 'water'])
assert.equal(catalog.resources.find((r) => r.resource_id === 'water').unit, 'м³')
assert.deepEqual(catalog.branch_types.map((t) => t.id).sort(), ['district', 'rural', 'urban'])
assert.equal(catalog.custom_fields.length, 4)
const network = await call('networkUsage', { as: 'manager', period: '2026-10' })
assert.deepEqual(
  network.map((u) => [u.branch_id, u.quantity, u.cost_rub, u.quantity_per_m2]),
  [
    ['branch-a', '19', '1149.12', '0.1583'],
    ['branch-b', '28', '1693.44', '0.1867'],
  ],
)
const live = await call('calculation', oct)
assert.equal(network[1].calculation_id, live.calculation_id)
const months = await call('branchUsage', {
  as: 'employee',
  branch: 'branch-b',
  query: { resource_id: 'water', from: '2026-09', to: '2026-10' },
})
assert.deepEqual(months.map((u) => u.quantity), ['20', '28'])
const queue = await call('networkAlerts', { as: 'manager', period: '2026-10' })
assert.deepEqual(
  queue.map((c) => [c.branch_id, c.queue, c.priority_rub]),
  [
    ['branch-b', 'check_consumption', '302.40'],
    ['branch-a', 'insufficient_data', null],
  ],
)
await call('resetDemo', { as: 'manager', status: 403 })
const [unrated] = await call('alerts', { ...oct, branch: 'branch-a' })
assert.equal(unrated.queue, 'insufficient_data')
assert.deepEqual(unrated.signals, [])
assert.equal(unrated.priority_rub, null)
const auth = { headers: { Authorization: 'Bearer ' + tokens.manager } }
assert.equal(
  (await fetch(base + '/branches/branch-b/calculation?period=2026-10', auth)).status,
  400,
)
const origin = new URL(base).origin
const page = await fetch(origin + '/')
for (const header of ['content-security-policy', 'x-content-type-options', 'x-frame-options', 'referrer-policy'])
  assert.ok(page.headers.get(header), 'missing ' + header)
assert.equal((await fetch(origin + '/assets/')).status, 404)
const unknownRoute = await fetch(base + '/does-not-exist')
assert.equal(unknownRoute.status, 404)
assert.match(unknownRoute.headers.get('content-type'), /application\/json/)
if (process.argv.includes('--workflow')) {
  const newOrders = await Promise.all([
    call('requestWork', { ...b, body: payload }),
    call('requestWork', { ...b, body: payload }),
  ])
  const [order, repeat] = newOrders
  assert.deepEqual(order, repeat)
  assert.equal(order.status, 'requested')
  assert.deepEqual(order.original_basis, cards[0])
  assert.equal((await call('works', b)).length, 1)
  const file = await readFile(
    new URL('examples/readings.csv', import.meta.url),
    'utf8',
  )
  const employee = { as: 'employee', branch: 'branch-b' }
  assert.equal(
    (await call('importReadings', { ...employee, body: file })).unchanged,
    1,
  )
  await call('importReadings', {
    ...employee,
    body: file.replace('1268', '1269'),
    status: 409,
  })
  try {
    await call('recordReading', {
      ...employee,
      body: { ...recorded, value: '1260' },
    })
    const changed = await call('calculation', oct)
    assert.equal(changed.quantity, '20')
    const stored = await call('networkUsage', { as: 'manager', period: '2026-10' })
    assert.equal(stored.find((u) => u.branch_id === 'branch-b').quantity, '20')
    assert.equal((await call('networkWorks', { as: 'operations' })).length, 1)
    const below = await call('recordReading', {
      ...employee,
      body: { ...recorded, value: '1230' },
      status: 409,
    })
    assert.match(below.message, /на 2026-09-30 записано 1240, введено 1230/)
    const current = await call('work', { ...b, work: order.work_id })
    assert.deepEqual(current.original_basis, order.original_basis)
    assert.notEqual(
      current.original_basis.calculation_id,
      changed.calculation_id,
    )
    assert.deepEqual(await call('requestWork', { ...b, body: payload }), order)
    const assigned = await call('assignWork', {
      as: 'operations',
      branch: 'branch-b',
      work: order.work_id,
      body: await example('assignment'),
    })
    assert.equal(assigned.status, 'assigned')
    assert.deepEqual(assigned.original_basis, order.original_basis)
  } finally {
    await call('recordReading', { ...employee, body: recorded })
  }
  const png = Buffer.from(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
    'base64',
  )
  const form = new FormData()
  form.append('file', new Blob([png], { type: 'image/png' }), 'facade.png')
  const uploadFor = async (as, branch) =>
    fetch(`${base}/branches/${branch}/photos`, {
      method: 'POST',
      headers: { Authorization: 'Bearer ' + tokens[as] },
      body: form,
    })
  assert.equal((await uploadFor('manager', 'branch-b')).status, 403)
  assert.equal((await uploadFor('employee', 'branch-a')).status, 403)
  assert.equal((await uploadFor('admin', 'missing-branch')).status, 404)
  const badWorkRes = await fetch(base + '/branches/branch-b/works/not-a-uuid', {
    headers: { Authorization: 'Bearer ' + tokens.manager },
  })
  assert.equal(badWorkRes.status, 400)
  const uploadedRes = await uploadFor('head', 'branch-a')
  assert.equal(uploadedRes.status, 201)
  const photo = response('uploadPhoto', await uploadedRes.json(), 201)
  const photos = await call('listPhotos', { as: 'admin', branch: 'branch-a' })
  assert.equal(photos.length, 1)
  assert.equal(photos[0].photo_id, photo.photo_id)
  const forbiddenImg = await fetch(
    `${base}/branches/branch-a/photos/${photo.photo_id}`,
    { headers: { Authorization: 'Bearer ' + tokens.employee } },
  )
  assert.equal(forbiddenImg.status, 403)
  const okImg = await fetch(
    `${base}/branches/branch-a/photos/${photo.photo_id}`,
    { headers: { Authorization: 'Bearer ' + tokens.head } },
  )
  assert.equal(okImg.status, 200)
  assert.equal(okImg.headers.get('content-type'), 'image/png')
  assert.deepEqual(Buffer.from(await okImg.arrayBuffer()), png)
  const delRes = await fetch(
    `${base}/branches/branch-a/photos/${photo.photo_id}`,
    {
      method: 'DELETE',
      headers: { Authorization: 'Bearer ' + tokens.head },
    },
  )
  assert.equal(delRes.status, 204)
  assert.deepEqual(await call('listPhotos', { as: 'head', branch: 'branch-a' }), [])
}
if (process.argv.includes('--workflow')) {
  // A reviewer's edits are undone by the admin reset.
  await call('recordReading', {
    as: 'employee',
    branch: 'branch-b',
    body: { ...recorded, value: '1262' },
  })
  const reset = await call('resetDemo', { as: 'admin' })
  assert.match(reset.message, /восстановлены/)
  assert.equal((await call('calculation', oct)).quantity, '28')
  assert.equal((await call('networkUsage', { as: 'manager', period: '2026-10' }))[1].quantity, '28')
  assert.deepEqual(await call('works', b), [])
}
console.log(
  'Пять ролей, область доступа и водный сценарий прошли проверку' +
    (process.argv.includes('--workflow')
      ? ', включая жизненный цикл заявки.'
      : '.'),
)
