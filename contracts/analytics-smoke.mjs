import assert from 'node:assert/strict'
import { call, tokens } from './smoke-client.mjs'

// Read-only checks; run after the base workflow, before admin-smoke changes roles.
const afterAdmin = process.argv.includes('--after-admin')
for (const login of ['manager', 'employee', 'head', 'admin']) {
  const session = await call('login', {
    body: { login, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' },
  })
  tokens[login] = session.data.token
}
const query = { period: '2026-10', resources: 'water' }
const overview = (as, extra = {}) =>
  call('analyticsOverview', { as, query: { ...query, ...extra } })
const water = (row) =>
  row.metrics.find((metric) => metric.resource_id === 'water')

if (afterAdmin) {
  const employee = await overview('employee')
  assert.deepEqual(employee.rows, [])
  assert.deepEqual(employee.weather, [])
  assert.deepEqual(employee.regions, [])
  const manager = await overview('manager')
  const branch = manager.rows.find((row) => row.branch_id === 'branch-b')
  assert.equal(branch.priority_rub, '305.00')
  assert.equal(water(branch).quantity_per_visitor, '0.035')
  console.log(
    'Аналитика учитывает изменённый тариф, отзыв доступа скрывает строки и погоду.'
  )
} else {
  await call('analyticsOverview', { query, status: 401 })
  const manager = await overview('manager')
  assert.equal(manager.rows.length, 5)
  assert.equal(manager.rows[0].branch_id, 'branch-b')
  assert.equal(manager.rows[0].rank, 1)
  assert.equal(manager.rows[0].priority_rub, '302.40')
  assert.equal(manager.summary.ranked, 4)
  assert.equal(manager.summary.unranked, 1)
  assert.equal(manager.summary.priority_rub, '302.40')
  const branch = manager.rows[0]
  assert.equal(branch.attendance.visitors, 800)
  assert.equal(branch.attendance.source, 'synthetic_demo')
  assert.equal(water(branch).quantity, '28')
  assert.equal(water(branch).quantity_per_m2, '0.186667')
  assert.equal(water(branch).quantity_per_visitor, '0.035')
  assert.equal(manager.weather.length, 1)
  assert.equal(manager.weather[0].region_id, '77')
  assert.equal(Number(manager.weather[0].temperature_delta_c), -0.4)

  const partial = await overview('manager', { resources: 'water,EL' })
  assert.equal(partial.rows.length, 5)
  assert.equal(partial.summary.ranked, 0)
  assert.equal(partial.summary.priority_rub, null)
  assert.ok(
    partial.rows.every(
      (row) =>
        row.rank === null &&
        row.priority_rub === null &&
        row.rank_reasons.length > 0
    )
  )
  assert.equal(
    water(partial.rows.find((row) => row.branch_id === 'branch-b'))
      .priority_rub,
    '302.40'
  )

  const none = await overview('manager', { resources: '' })
  assert.equal(none.summary.ranked, 0)
  assert.ok(none.rows.every((row) => row.rank_status === 'no_selection'))
  const foreign = await overview('employee', { region_id: '47' })
  assert.deepEqual(foreign.rows, [])
  assert.deepEqual(foreign.weather, [])
  const employee = await overview('employee')
  assert.equal(employee.rows.length, 1)
  assert.equal(employee.rows[0].branch_id, 'branch-b')
  assert.equal(employee.rows[0].priority_rub, '483.84')

  const admin = await overview('admin')
  assert.equal(admin.rows.length, 281)
  assert.deepEqual(admin.weather.map((item) => item.region_id).sort(), [
    '16',
    '23',
    '24',
    '25',
    '47',
    '52',
    '54',
    '59',
    '61',
    '63',
    '66',
    '77',
  ])
  assert.equal(
    admin.rows.find((row) => row.branch_id === 'OPS-47-001').attendance.source,
    'synthetic_archive'
  )
  const closed = await overview('admin', { period: '2025-08', region_id: '47' })
  const closure = closed.rows.find((row) => row.branch_id === 'OPS-47-011')
  assert.equal(closure.attendance.visitors, 0)
  assert.match(closure.attendance.context, /ремонт/)

  for (const invalid of [
    { resources: 'UNKNOWN' },
    { resources: 'water,water' },
    { period: '2026-13' },
  ]) {
    await call('analyticsOverview', {
      as: 'manager',
      query: { ...query, ...invalid },
      status: 400,
    })
  }
  console.log(
    'Региональная аналитика: метрики, выбор ресурсов, исключение неполных оценок, погода и область доступа прошли проверку.'
  )
}
