import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { response, example } from './validation.mjs'
import { base, call, tokens } from './smoke-client.mjs'

// The workflow creates a work order. Run it against a disposable Compose project.
const demoBranchIDs = ['branch-a', 'branch-b', 'branch-peer-1', 'branch-peer-2', 'branch-peer-3']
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
  assert.equal(me.can_administer, login === 'admin')
  const listed = await call('branches', { as: login })
  assert.deepEqual(
    listed.map((b) => b.branch_id),
    me.branch_ids,
  )
  if (login === 'admin') {
    const archive = listed.filter((item) => item.branch_id.startsWith('OPS-'))
    assert.equal(archive.length, 36)
    assert.equal(listed.filter((item) => item.branch_id.startsWith('NET-')).length, 240)
    assert.equal(new Set(me.branch_ids).size, 281)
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
        : demoBranchIDs,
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
assert.deepEqual(demoBranches.map((b) => b.branch_id), demoBranchIDs)
const demoB = await call('branch', { as: 'employee', branch: 'branch-b' })
assert.equal(demoB.region_id, '77')
assert.equal(demoB.type_id, 'urban')
assert.deepEqual(demoB.opening_hours, [])
assert.deepEqual(demoB.equipment, [])
assert.deepEqual(await call('branches', { as: 'employee', query: { region_id: '47' } }), [])
assert.deepEqual(await call('branches', { as: 'admin', query: { region_id: '77', type_id: 'district' } }), [])
await call('branch', { as: 'employee', branch: 'OPS-47-005', status: 403 })
const efficiencyQuery = { resource_id: 'EL', period: '2026-10' }
const tasikino = { branch: 'OPS-24-011', query: efficiencyQuery }
await call('branchEfficiency', { ...tasikino, status: 401 })
await call('branchEfficiency', { ...tasikino, as: 'employee', status: 403 })
await call('branchEfficiency', { ...tasikino, as: 'admin', query: { ...efficiencyQuery, resource_id: 'unknown' }, status: 400 })
const archiveEfficiency = await call('branchEfficiency', { ...tasikino, as: 'admin' })
assert.equal(archiveEfficiency.status, 'assessed')
assert.equal(archiveEfficiency.quantity, '2584.2')
assert.equal(archiveEfficiency.index, '102.56')
assert.equal(archiveEfficiency.modeled_overrun.excess_cost_rub, '452.64')
const newEfficiency = await call('branchEfficiency', { as: 'admin', branch: 'NET-66-EKB-SORT-01', query: efficiencyQuery })
assert.equal(newEfficiency.status, 'assessed')
assert.equal(newEfficiency.quantity, '68391.54')
assert.ok(Number(newEfficiency.index) > 150 && Number(newEfficiency.index) < 175)
assert.ok(Number(newEfficiency.modeled_overrun.excess_cost_rub) > 0)
const zeroEfficiency = await call('branchEfficiency', { as: 'admin', branch: 'NET-16-KZN-OPS-02', query: efficiencyQuery })
assert.equal(zeroEfficiency.status, 'unconfirmed_zero')
assert.equal(zeroEfficiency.quantity, '0')
assert.equal(zeroEfficiency.index, null)
const deviationsQuery = { period: '2026-10' }
await call('electricityDeviations', { query: deviationsQuery, status: 401 })
await call('electricityDeviations', { as: 'admin', query: { period: '2026-13' }, status: 400 })
const employeeDeviations = await call('electricityDeviations', { as: 'employee', query: deviationsQuery })
assert.deepEqual(Object.keys(employeeDeviations), ['branch-b'])
const deviations = await call('electricityDeviations', { as: 'admin', query: deviationsQuery })
assert.equal(deviations['OPS-24-011'].index, archiveEfficiency.index)
assert.equal(deviations['OPS-24-011'].expected_kwh, archiveEfficiency.expected_quantity)
assert.equal(deviations['OPS-24-011'].excess_cost_rub, archiveEfficiency.modeled_overrun.excess_cost_rub)
assert.equal(deviations['OPS-24-011'].actual_cost_rub, '18141.08')
assert.ok(Object.values(deviations).some((entry) => Number(entry.index) < 100 && entry.excess_cost_rub === '0.00'))
assert.equal(deviations['NET-66-EKB-SORT-01'].index, newEfficiency.index)
assert.equal(deviations['NET-66-EKB-SORT-01'].excess_cost_rub, newEfficiency.modeled_overrun.excess_cost_rub)
assert.equal(deviations['NET-16-KZN-OPS-02'].status, 'unconfirmed_zero')
assert.equal(deviations['NET-16-KZN-OPS-02'].index, null)
await call('resourceRating', { query: deviationsQuery, status: 401 })
await call('resourceRating', { as: 'admin', query: { period: '2026-13' }, status: 400 })
const employeeRating = await call('resourceRating', { as: 'employee', query: deviationsQuery })
assert.deepEqual(Object.keys(employeeRating.objects), ['branch-b'])
const rating = await call('resourceRating', { as: 'admin', query: deviationsQuery })
const tasikinoRating = rating.objects['OPS-24-011']
assert.deepEqual(tasikinoRating.resources.map((item) => item.resource_id), ['EL', 'water'])
assert.ok(tasikinoRating.resources.every((item) => item.status === 'assessed'))
const prices = new Map(rating.reference_prices.map((item) => [item.resource_id, Number(item.rate)]))
const weighted = (key) => tasikinoRating.resources.reduce((sum, item) => sum + Number(item[key]) * prices.get(item.resource_id), 0)
assert.equal(tasikinoRating.index, (100 * weighted('quantity') / weighted('expected_quantity')).toFixed(2))
assert.ok(Object.values(rating.objects).some((item) => item.index !== null && item.resources.some((resource) => resource.resource_id === 'HEAT')))
assert.ok(Object.values(rating.objects).some((item) => item.index !== null && item.resources.some((resource) => resource.resource_id === 'GAS')))
const networkRatings = Object.entries(rating.objects).filter(([id]) => id.startsWith('NET-'))
assert.equal(networkRatings.length, 240)
assert.equal(networkRatings.filter(([, item]) => item.index !== null).length, 238)
assert.ok(Number(rating.objects['NET-66-EKB-SORT-01'].index) > 140)
const ordinaryRating = Number(rating.objects['NET-66-EKB-OPS-01'].index)
assert.ok(ordinaryRating >= 90 && ordinaryRating <= 110)
assert.equal(rating.objects['NET-66-NTG-OFF-02'].index, null)
assert.equal(rating.objects['NET-66-NTG-OFF-02'].resources.find((item) => item.resource_id === 'EL').status, 'incomplete_current_data')
assert.equal(rating.objects['NET-16-KZN-OPS-02'].index, null)
assert.equal(rating.objects['NET-16-KZN-OPS-02'].resources.find((item) => item.resource_id === 'EL').status, 'unconfirmed_zero')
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
    assert.equal(me.can_administer, false)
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
const demoBranchWorks = (await call('works', b)).filter((work) => work.alert_id.startsWith('demo-ops-'))
const demoNetworkWorks = (await call('networkWorks', { as: 'operations' }))
  .filter((work) => work.alert_id.startsWith('demo-ops-'))
assert.deepEqual(demoBranchWorks.map((work) => work.status), ['requested', 'assigned'])
assert.equal(new Set(demoNetworkWorks.map((work) => work.branch_id)).size, 5)
assert.deepEqual((await call('works', { as: 'head', branch: 'branch-a' }))
  .filter((work) => work.alert_id.startsWith('demo-ops-')).map((work) => work.status), ['requested', 'assigned'])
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
// An employee sees only their own history; peer benchmarks must not leak
// through the same endpoint when the caller cannot open the peer branches.
const [employeeCard] = await call('alerts', { ...oct, as: 'employee' })
assert.deepEqual(employeeCard.signals.map((signal) => signal.basis), ['own_history'])
assert.equal(employeeCard.priority_rub, '483.84')
assert.match(employeeCard.recommendation, /Группа не расширялась/)
const catalog = await call('catalog', { as: 'employee' })
assert.deepEqual(catalog.resources.map((r) => r.resource_id), ['EL', 'GAS', 'HEAT', 'water'])
assert.equal(catalog.resources.find((r) => r.resource_id === 'water').unit, 'м³')
assert.deepEqual(catalog.branch_types.map((t) => t.id).sort(), [
  'district', 'logistics_center', 'office', 'ops', 'rural', 'sorting_center', 'urban', 'warehouse',
])
assert.equal(catalog.custom_fields.length, 4)
const network = await call('networkUsage', { as: 'manager', period: '2026-10' })
assert.deepEqual(
  network.map((u) => [u.branch_id, u.quantity, u.cost_rub, u.quantity_per_m2]),
  [
    ['branch-a', '19', '1149.12', '0.1583'],
    ['branch-b', '28', '1693.44', '0.1867'],
    ['branch-peer-1', '22', '1330.56', '0.1467'],
    ['branch-peer-2', '23', '1391.04', '0.1533'],
    ['branch-peer-3', '24', '1451.52', '0.1600'],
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
const demoResources = await call('branchMeteringResources', { as: 'employee', branch: 'branch-b' })
assert.deepEqual(demoResources.map((r) => r.resource_id), ['water'])
await call('branchMeteringResources', { as: 'employee', branch: 'branch-a', status: 403 })
assert.deepEqual(
  new Set((await call('branchMeteringResources', { as: 'admin', branch: 'OPS-47-005' })).map((r) => r.resource_id)),
  new Set(['water', 'EL', 'HEAT']),
)

assert.ok((await call('branchMeteringResources', { as: 'admin', branch: 'OPS-23-009' })).some((r) => r.resource_id === 'GAS'))

const exportURL = (branch, format) => new URL(
  `${base}/branches/${branch}/metering/export?resource_id=water&period=2026-10&kind=calculation&format=${format}`,
)
const exportHeaders = { Authorization: 'Bearer ' + tokens.employee }
const csvExport = await fetch(exportURL('branch-b', 'csv'), { headers: exportHeaders })
assert.equal(csvExport.status, 200)
assert.match(csvExport.headers.get('content-type'), /^text\/csv/)
assert.match(await csvExport.text(), /branch-b;water;2026-10;;м³;28;1693,44;/)
const xlsxExport = await fetch(exportURL('branch-b', 'xlsx'), { headers: exportHeaders })
assert.equal(xlsxExport.status, 200)
assert.equal(xlsxExport.headers.get('content-type'), 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet')
assert.equal(new Uint8Array(await xlsxExport.arrayBuffer()).slice(0, 4).join(','), '80,75,3,4')
assert.equal((await fetch(exportURL('branch-a', 'csv'), { headers: exportHeaders })).status, 403)

if (process.argv.includes('--workflow')) {
  const newOrders = await Promise.all([
    call('requestWork', { ...b, body: payload }),
    call('requestWork', { ...b, body: payload }),
  ])
  const [order, repeat] = newOrders
  assert.deepEqual(order, repeat)
  assert.equal(order.status, 'requested')
  assert.deepEqual(order.original_basis, cards[0])
  assert.equal((await call('works', b)).length, demoBranchWorks.length + 1)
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
  const report = await call('importReadingsReport', {
    ...employee,
    body: file.trimEnd().split('\n').map((line) => line.replaceAll(',', ';')).join('\n') +
      '\nbranch-b;unknown;2026-10-31;80,00;м³\nbranch-b;water-b-01;2026-10-31;1268,00;м³\n',
  })
  assert.deepEqual(report.rows.map((row) => [row.line, row.status, row.code || null]), [
    [2, 'unchanged', null], [3, 'rejected', 'unknown_meter'], [4, 'unchanged', 'duplicate_of_first_row'],
  ])
  const growthTask = await call('requestClarification', {
    ...b, body: { resource_id: 'water', period: '2026-10' },
  })
  assert.equal(growthTask.source_queue, 'check_consumption')
  try {
    await call('recordReading', {
      ...employee,
      body: { ...recorded, value: '1260' },
    })
    const changed = await call('calculation', oct)
    assert.equal(changed.quantity, '20')
    const correctedTask = (await call('clarifications', employee))
      .find((task) => task.clarification_id === growthTask.clarification_id)
    assert.equal(correctedTask.status, 'reading_updated')
    assert.equal(correctedTask.calculation_id, changed.calculation_id)
    const stored = await call('networkUsage', { as: 'manager', period: '2026-10' })
    assert.equal(stored.find((u) => u.branch_id === 'branch-b').quantity, '20')
    assert.equal((await call('networkWorks', { as: 'operations' })).length, demoNetworkWorks.length + 1)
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
  const key = { resource_id: 'water', period: '2026-10' }
  const head = { as: 'head', branch: 'branch-a' }
  const employee = { as: 'employee', branch: 'branch-b' }
  const zeroA = { meter_id: 'water-a-01', reading_date: '2026-10-31', value: '1020' }
  await call('recordReading', { ...head, body: zeroA })
  const openA = await call('requestClarification', { ...head, body: key })
  assert.equal(openA.reason_code, 'suspicious_zero')
  const escalate = { action: 'escalate', note: 'Счётчик завис', work_type: 'inspection' }
  const [first, second] = await Promise.all([
    call('resolveClarificationByKey', { ...head, body: { ...key, ...escalate } }),
    call('resolveClarification', { ...head, clarification: openA.clarification_id, body: escalate }),
  ])
  assert.equal(first.status, 'escalated')
  assert.ok(first.escalated_work_id)
  assert.equal(first.escalated_work_id, second.escalated_work_id)
  const inspection = { ...head, work: first.escalated_work_id }
  assert.equal((await call('work', inspection)).execution_scope, 'operations')
  assert.deepEqual((await call('works', head))
    .filter((work) => work.original_basis?.alert_id === openA.alert_id)
    .map((work) => work.work_id), [first.escalated_work_id])
  await call('assignWork', { ...inspection, body: await example('assignment'), status: 403 })
  await call('transitionWork', {
    ...inspection, body: { from_status: 'requested', status: 'cancelled', result: 'Проверка' }, status: 403,
  })
  const assignedInspection = await call('assignWork', {
    ...inspection, as: 'operations', body: await example('assignment'),
  })
  assert.equal(assignedInspection.status, 'assigned')

  // Leave the comparables as the sole basis for the manager's zero alert.
  const setReading = (reading_date, value) => call('recordReading', {
    ...employee, body: { ...recorded, reading_date, value },
  })
  for (const date of ['2026-08-31', '2026-07-31', '2026-06-30', recorded.reading_date]) {
    await setReading(date, '1240')
  }
  const peerTask = await call('requestClarification', { ...b, body: key })
  assert.equal(peerTask.reason_code, 'suspicious_zero')
  assert.equal((await call('alerts', { ...employee, period: key.period }))
    .some((alert) => alert.queue === 'clarify_data'), false)
  assert.equal((await setReading(recorded.reading_date, '1240')).unchanged, 1)
  const peerTaskStatus = async () => (await call('clarifications', employee))
    .find((task) => task.clarification_id === peerTask.clarification_id).status
  assert.equal(await peerTaskStatus(), 'open')
  // An extra reading changes the calculation version while preserving zero usage.
  await setReading('2026-10-15', '1240')
  const [peerAlert] = await call('alerts', oct)
  assert.equal(peerAlert.reason_code, 'suspicious_zero')
  assert.notEqual(peerAlert.calculation_id, peerTask.calculation_id)
  assert.equal(await peerTaskStatus(), 'open')
  await setReading(recorded.reading_date, '1260')
  assert.equal(await peerTaskStatus(), 'reading_updated')

  // A reviewer's edits are undone by the admin reset.
  await call('recordReading', {
    as: 'employee',
    branch: 'branch-b',
    body: { ...recorded, value: '1262' },
  })
  const resetEvent = {
    meter_id: 'water-b-01', event_date: '2026-10-31', kind: 'reset', previous_final: '1262', new_initial: '0',
  }
  await call('recordMeterEvent', { as: 'manager', branch: 'branch-b', body: resetEvent, status: 403 })
  await call('recordMeterEvent', { as: 'employee', branch: 'branch-b', body: resetEvent })
  const resetCounter = await call('calculation', oct)
  assert.equal(resetCounter.quantity, '22')
  assert.deepEqual(resetCounter.meters[0].counter_events, [resetEvent])
  const reset = await call('resetDemo', { as: 'admin' })
  assert.match(reset.message, /восстановлены/)
  const restored = await call('calculation', oct)
  assert.equal(restored.quantity, '28')
  assert.equal(restored.meters[0].counter_events, undefined)
  assert.equal((await call('networkUsage', { as: 'manager', period: '2026-10' }))[1].quantity, '28')
  assert.deepEqual(await call('works', b), demoBranchWorks)
}
console.log(
  'Пять ролей, область доступа и водный сценарий прошли проверку' +
    (process.argv.includes('--workflow')
      ? ', включая жизненный цикл заявки.'
      : '.'),
)

if (process.argv.includes('--workflow')) await import('./network-smoke.mjs')
