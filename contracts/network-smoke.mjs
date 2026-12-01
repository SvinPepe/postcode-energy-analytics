import assert from 'node:assert/strict'
import { call, tokens } from './smoke-client.mjs'

const federal = 'network-federal'
const regional = 'network-regional'
const city = 'network-city'
const facility = 'network-facility'
const employee = 'network-employee'
const operations = 'network-operations'
const branch = 'NET-66-EKB-SORT-01'
const foreignBranch = 'NET-66-NTG-SORT-01'
const cityQuery = { region_id: '66', city_id: '66-ekb' }
const periodQuery = { resource_id: 'EL', period: '2026-10' }
const afterRestart = process.argv.includes('--after-restart')
const workflow = process.argv.includes('--workflow')

async function login(name) {
  if (tokens[name]) return
  const session = await call('login', {
    body: { login: name, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' },
  })
  tokens[name] = session.data.token
}

const identities = [
  [federal, 'federal_manager', 281], [regional, 'regional_manager', 30],
  [city, 'city_manager', afterRestart ? 0 : 10], [facility, 'branch_manager', 1],
  [employee, 'employee', 1],
]
await call('networkAnalytics', { status: 401 })
await call('networkMapTile', { z: '2', x: '1', y: '1', status: 401 })
for (const [as, role, count] of identities) {
  await login(as)
  const me = await call('me', { as })
  assert.equal(me.role, role)
  assert.equal(me.branch_ids.length, count)
  assert.equal(me.can_record, as === facility || as === employee)
  assert.equal(me.can_request, as === regional || as === city)
  assert.equal(me.can_perform_work, as === facility)
  if (as === employee) assert.deepEqual(me.branch_ids, [branch])
}
assert.equal((await call('branch', { as: employee, branch })).type_id, 'sorting_center')
await call('networkMapTile', { as: employee, z: '2', x: '4', y: '1', status: 400 })
await call('branch', { as: employee, branch: foreignBranch, status: 403 })

const network = (as, query) => call('networkAnalytics', { as, query })
const national = await network(federal)
assert.equal(national.level, 'region')
assert.equal(national.period, '2026-10')
assert.equal(national.rows.length, 12)
assert.equal(national.summary.object_count, 281)
assert.equal(national.summary.assessed_count, 275)
assert.equal(national.rows.reduce((sum, row) => sum + row.object_count, 0), 281)
const weightedIndex = 100 * Number(national.summary.actual_kwh) / Number(national.summary.expected_kwh)
assert.ok(Math.abs(Number(national.summary.index) - weightedIndex) < 0.006)

const region = await network(regional, { region_id: '66' })
assert.equal(region.level, 'city')
assert.equal(region.rows.length, 3)
assert.equal(region.summary.object_count, 30)
const sorted = await network(federal, { ...cityQuery, kind: 'sorting_center' })
assert.equal(sorted.rows.length, 2)
assert.ok(sorted.rows.every((row) => row.kind === 'sorting_center' && row.longitude != null))

const own = await network(facility, cityQuery)
assert.deepEqual(own.rows.map((row) => row.branch_id), [branch])
assert.equal(own.rows[0].data_source, 'synthetic_network')
assert.equal(own.rows[0].expected_kwh, '41958')
assert.equal(own.rows[0].index, afterRestart ? '163.24' : '163.00')
assert.equal(own.rows[0].index_change, afterRestart ? '8.24' : '8.00')
if (!afterRestart) assert.equal(own.rows[0].excess_cost_rub, '202745.25')

const unmeasured = await network(federal, { region_id: '66', city_id: '66-ntg', kind: 'office' })
assert.equal(unmeasured.summary.object_count, 2)
assert.equal(unmeasured.summary.assessed_count, 1)
assert.equal(unmeasured.rows.find((row) => row.id === 'NET-66-NTG-OFF-02').index, null)
const zero = await network(federal, { region_id: '16', city_id: '16-kzn', kind: 'ops' })
assert.equal(zero.rows.find((row) => row.id === 'NET-16-KZN-OPS-02').index, '0.00')

const water = await network(facility, { ...cityQuery, resource_id: 'water' })
assert.equal(water.unit, 'м³')
assert.equal(water.summary.index, own.summary.index)
assert.notEqual(water.summary.quantity, own.summary.quantity)
assert.deepEqual((await network(city, { region_id: '66', city_id: '66-ntg' })).rows, [])
assert.deepEqual((await network(regional, { region_id: '16' })).rows, [])
await call('networkAnalytics', { as: federal, query: { period: '2026-13' }, status: 400 })
await call('branch', { as: city, branch: foreignBranch, status: 403 })
await call('exportMetering', { as: city, branch: foreignBranch, status: 403 })
await call('assistantAsk', { as: city, branch: foreignBranch, query: periodQuery, body: { question: 'Каков расход?' }, status: 403 })

if (workflow && !afterRestart) {
  await login(operations)
  const card = await call('branch', { as: city, branch })
  assert.equal(card.type_id, 'sorting_center')
  const planned = { title: 'Проверка оборудования', work_type: 'maintenance', due_date: '2026-12-06', assignee: '', contractor_id: '' }
  await call('planWork', { as: federal, branch, body: planned, status: 403 })
  await call('planWork', { as: city, branch: foreignBranch, body: planned, status: 403 })
  assert.equal((await call('planWork', { as: city, branch, body: planned })).status, 'requested')
  const [alert] = await call('alerts', { as: regional, branch, query: periodQuery })
  assert.equal(alert.queue, 'check_consumption')
  const request = { alert_id: alert.alert_id, ...periodQuery }
  const work = await call('requestWork', { as: regional, branch, body: request })
  assert.equal(work.status, 'requested')
  const workPath = { branch, work: work.work_id }
  const assignment = { assignee: 'Ответственный за объект', due_date: '2026-12-06' }
  await call('assignWork', { as: facility, ...workPath, body: assignment, status: 403 })
  await call('assignWork', { as: operations, ...workPath, body: assignment })
  await call('transitionWork', { as: facility, ...workPath, body: { from_status: 'assigned', status: 'cancelled', result: 'Отмена' }, status: 403 })
  const transition = (from, status, result = '') => call('transitionWork', {
    as: facility, ...workPath, body: { from_status: from, status, result },
  })
  assert.equal((await transition('assigned', 'in_progress')).status, 'in_progress')
  assert.equal((await transition('in_progress', 'completed', 'Оборудование проверено.')).status, 'completed')

  const calculation = await call('calculation', { as: facility, branch, query: periodQuery })
  const latest = calculation.meters[0].readings.find((reading) => reading.reading_date === '2026-10-31')
  const edited = { ...latest, value: (Number(latest.value) + 100).toFixed(3) }
  await call('recordReading', { as: facility, branch, body: edited })
  assert.equal((await network(facility, cityQuery)).summary.index, '163.24')

  await login('admin')
  const { user_id: user } = await call('me', { as: city })
  await call('adminSetBranchAccess', { as: 'admin', user, body: { branch_ids: [foreignBranch] }, status: 400 })
  await call('adminSetBranchAccess', { as: 'admin', user, body: { branch_ids: [] } })
  assert.equal((await network(city, cityQuery)).summary.object_count, 0)
  await call('branch', { as: city, branch, status: 403 })
}

if (afterRestart) {
  const works = await call('works', { as: facility, branch })
  assert.ok(works.some((work) => work.status === 'completed' && work.result === 'Оборудование проверено.'))
  assert.equal((await network(city, cityQuery)).summary.object_count, 0)
}
console.log('Сеть: 281 объект, 12 регионов, роли, сводка и индекс проверены.' +
  (afterRestart ? ' Изменения показания, работы и доступа сохранились после перезапуска.' :
    workflow ? ' Проверены заявка, выполнение, показание и отзыв доступа.' : ''))
