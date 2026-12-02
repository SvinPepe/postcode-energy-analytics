import assert from 'node:assert/strict'
import { base, call, tokens } from './smoke-client.mjs'
import { example } from './validation.mjs'

// This workflow changes shared fixtures. Use a disposable database.
const archiveEmployee = 'USR-BRANCH_EMPLOYEE-OPS-47-005'
const archiveBranch = 'OPS-47-005'
const admin = { as: 'admin' }
const afterRestart = process.argv.includes('--after-restart')
const fixture = await example('admin')
const { branch_id: branch, ...branchInput } = fixture.branch
const onboardingCategory = 'Проверка нового объекта'
const onboardingPeriod = '2026-10'
const archivePassword = process.env.ARCHIVE_DEMO_PASSWORD
assert.ok(archivePassword, 'Задайте ARCHIVE_DEMO_PASSWORD при первом запуске проверочной БД.')

for (const login of ['admin', 'employee', archiveEmployee, 'head', 'manager', 'operations', 'USR-ADMIN']) {
  const password = login.startsWith('USR-')
    ? archivePassword
    : process.env.DEMO_PASSWORD || 'PostCode-demo1!'
  const session = await call('login', { body: { login, password } })
  tokens[login] = session.data.token
  assert.equal((await call('me', { as: login })).can_administer, login === 'admin')
}

async function verifyOct(cost, costStatus = 'complete') {
  const month = { ...admin, branch: 'branch-b', period: '2026-10' }
  const calculation = await call('calculation', month)
  const usage = await call('networkUsage', { ...admin, period: month.period })
  const saved = usage.find((item) => item.branch_id === month.branch)
  assert.ok(saved)
  assert.equal(calculation.cost_rub, cost)
  assert.equal(calculation.cost_status, costStatus)
  assert.equal(saved.cost_rub, cost)
  assert.equal(saved.cost_status, costStatus)
  assert.equal(saved.calculation_id, calculation.calculation_id)
}

async function verifyRevocations() {
  for (const [as, original] of [['employee', 'branch-b'], [archiveEmployee, archiveBranch]]) {
    assert.deepEqual((await call('me', { as })).branch_ids, [])
    assert.deepEqual(await call('branches', { as }), [])
    await call('branch', { as, branch: original, status: 403 })
    await call('branch', { as, branch, status: 403 })
  }
}

async function verifyMeterSetup(as) {
  const options = await call('branchMeteringResources', { as, branch })
  assert.deepEqual(new Set(options.map((item) => item.resource_id)), new Set(fixture.meters.map((item) => item.resource_id)))
  for (const meter of fixture.meters) {
    const query = { resource_id: meter.resource_id, period: onboardingPeriod }
    const calc = await call('calculation', { as, branch, query })
    assert.equal(calc.unit, meter.unit)
    assert.equal(calc.quantity, '10')
    assert.equal(calc.cost_rub, '25.00')
    assert.equal(calc.meters[0].meter_id, meter.meter_id)
  }
}

async function enterOnboardingReadings() {
  const employee = { as: 'employee', branch }
  const csv = ['branch_id,meter_id,reading_date,reading_value,unit']
  for (const meter of fixture.meters) {
    await call('recordReading', {
      ...employee, body: { meter_id: meter.meter_id, reading_date: '2026-09-30', value: '100' },
    })
    csv.push(`${branch},${meter.meter_id},2026-10-31,110,${meter.unit}`)
  }
  const report = await call('importReadingsReport', { ...employee, body: csv.join('\n') + '\n' })
  assert.equal(report.inserted, fixture.meters.length)
  assert.equal(report.rejected, 0)
  await verifyMeterSetup('employee')

  const exportURL = `${base}/branches/${branch}/metering/export?resource_id=water&period=${onboardingPeriod}&kind=calculation&format=`
  const headers = { Authorization: 'Bearer ' + tokens.employee }
  const csvFile = await fetch(exportURL + 'csv', { headers })
  assert.equal(csvFile.status, 200)
  assert.ok((await csvFile.text()).includes(`${branch};water;${onboardingPeriod};;м³;10;25,00;`))
  const xlsxFile = await fetch(exportURL + 'xlsx', { headers })
  assert.equal(xlsxFile.status, 200)
  assert.equal(xlsxFile.headers.get('content-type'), 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet')
  assert.equal(new Uint8Array(await xlsxFile.arrayBuffer()).slice(0, 4).join(','), '80,75,3,4')
}

async function verifySavedRecords() {
  const catalog = await call('catalog', admin)
  for (const [kind, entry] of Object.entries(fixture.catalog)) {
    const saved = catalog[kind].find((item) => (item.id || item.resource_id) === entry.id)
    assert.equal(saved?.name, entry.name + ' · изменено')
  }
  const card = await call('adminBranch', { ...admin, branch })
  assert.equal(card.area_m2, '125.5')
  assert.deepEqual(card.opening_hours, [
    { iso_weekday: 1, opens_at: null, closes_at: null },
    { iso_weekday: 7, opens_at: null, closes_at: null },
  ])
  assert.equal(card.equipment[0].active, false)
  const publicCard = await call('branch', { ...admin, branch })
  assert.equal(publicCard.employee_name, 'employee')
  assert.equal(publicCard.manager_name, 'head')
  const tariffs = await call('adminTariffs', admin)
  assert.deepEqual(tariffs.find((item) => item.tariff_id === fixture.tariff.tariff_id), {
    ...fixture.tariff, unit: 'м³',
  })
  await verifyOct('1708.00')
  await verifyMeterSetup('admin')
}

async function runWorkflow() {
  const users = await call('adminUsers', admin)
  const userByLogin = (login) => users.find((item) => item.login === login)
  assert.equal(userByLogin('admin').access_editable, false)
  assert.deepEqual(userByLogin('employee').branch_ids, ['branch-b'])
  assert.deepEqual(userByLogin(archiveEmployee).branch_ids, [archiveBranch])
  const user = userByLogin('employee').user_id

  const paths = [
    ['adminUsers', {}],
    ['adminSetBranchAccess', { user }],
    ['adminBranch', { branch: archiveBranch }],
    ['adminCreateBranch', {}],
    ['adminUpdateBranch', { branch: archiveBranch }],
    ['adminRegisterMeter', { branch: archiveBranch }],
    ['adminCreateCatalogEntry', { kind: 'resources' }],
    ['adminUpdateCatalogEntry', { kind: 'resources', id: 'water' }],
    ['adminTariffs', {}],
    ['adminCreateTariff', {}],
    ['adminUpdateTariff', { tariff: 'msk-water-oct' }],
  ]
  for (const [operation, params] of paths) {
    await call(operation, { ...params, status: 401 })
    for (const as of ['employee', 'head', 'manager', 'operations', 'USR-ADMIN']) {
      await call(operation, { ...params, as, status: 403 })
    }
  }
  await call('adminBranch', { ...admin, branch: 'missing-ops', status: 404 })
  await call('adminSetBranchAccess', { ...admin, user: userByLogin('admin').user_id, body: { branch_ids: [] }, status: 409 })
  await call('adminSetBranchAccess', {
    ...admin, user: userByLogin('manager').user_id, body: { branch_ids: [archiveBranch] }, status: 400,
  })

  for (const [kind, entry] of Object.entries(fixture.catalog)) {
    await call('adminCreateCatalogEntry', { ...admin, kind, body: entry, status: 201 })
    const { id, ...body } = entry
    await call('adminUpdateCatalogEntry', {
      ...admin, kind, id, body: { ...body, name: body.name + ' · изменено' },
    })
  }
  const { id, name, unit_label, reading_step } = fixture.catalog.resources
  await call('adminUpdateCatalogEntry', {
    ...admin, kind: 'resources', id, body: { name, unit: 'м³', unit_label, reading_step }, status: 409,
  })

  const body = {
    ...branchInput,
    employee_user_id: user,
    manager_user_id: userByLogin('head').user_id,
    consumer_category: onboardingCategory,
  }
  await call('adminCreateBranch', { ...admin, body: { ...body, branch_id: branch }, status: 201 })
  await call('adminCreateBranch', { ...admin, body: { ...body, branch_id: branch }, status: 409 })
  assert.deepEqual((await call('adminBranch', { ...admin, branch })).opening_hours, body.opening_hours)
  const archived = await call('adminBranch', { ...admin, branch: archiveBranch })
  await call('adminUpdateBranch', {
    ...admin, branch, status: 409,
    body: { ...body, name: 'Несохранённое имя', equipment: [archived.equipment[0]] },
  })

  assert.deepEqual(await call('branchMeteringResources', { ...admin, branch }), [])
  const setup = { ...admin, branch }
  await call('adminRegisterMeter', { ...setup, status: 400, body: { meter_id: 'issue3-test-unknown', resource_id: 'UNKNOWN' } })
  await call('adminRegisterMeter', { ...setup, status: 404, branch: 'missing-ops', body: { meter_id: 'issue3-test-unknown', resource_id: 'water' } })
  for (const { unit, ...meter } of fixture.meters) {
    const saved = await call('adminRegisterMeter', { ...setup, status: 201, body: meter })
    assert.deepEqual(saved, { ...meter, unit })
    await call('adminCreateTariff', {
      ...admin,
      status: 201,
      body: {
        ...fixture.tariff,
        tariff_id: meter.meter_id,
        consumer_category: onboardingCategory,
        resource_id: meter.resource_id,
        valid_from: '2026-10-01',
        valid_until: '2026-11-01',
        rate_rub_per_unit: '2.5',
      },
    })
  }
  await call('adminRegisterMeter', {
    ...setup, status: 409, body: { meter_id: 'issue3-test-second-water', resource_id: 'water' },
  })
  await call('adminRegisterMeter', {
    ...setup, status: 409, body: { meter_id: fixture.meters[0].meter_id, resource_id: id },
  })
  assert.equal((await call('adminBranch', { ...admin, branch })).name, body.name)
  await call('adminUpdateBranch', {
    ...admin, branch,
    body: {
      ...body,
      area_m2: '125.5',
      opening_hours: [{ iso_weekday: 1, opens_at: null, closes_at: null }],
      equipment: [{ ...body.equipment[0], active: false }],
    },
  })

  await call('adminCreateTariff', { ...admin, body: fixture.tariff, status: 201 })
  const { tariff_id: tariff, unit, ...oct } = (await call('adminTariffs', admin))
    .find((item) => item.tariff_id === 'msk-water-oct')
  await call('adminCreateTariff', {
    ...admin, body: { ...oct, tariff_id: 'issue3-test-overlap' }, status: 409,
  })
  const { branch_id, ...demoBranch } = await call('adminBranch', { ...admin, branch: 'branch-b' })
  await verifyOct('1693.44')
  await call('adminUpdateTariff', { ...admin, tariff, body: { ...oct, includes_vat: true } })
  await verifyOct(null, 'missing_tariff')
  await call('adminUpdateBranch', { ...admin, branch: branch_id, body: { ...demoBranch, includes_vat: true } })
  await verifyOct('1693.44')
  await call('adminUpdateBranch', { ...admin, branch: branch_id, body: demoBranch })
  await verifyOct(null, 'missing_tariff')

  const reading = await example('reading')
  const employee = { as: 'employee', branch: 'branch-b' }
  await Promise.all([
    call('adminUpdateTariff', { ...admin, tariff, body: { ...oct, rate_rub_per_unit: '61.00' } }),
    call('recordReading', { ...employee, body: { ...reading, value: '1269' } }),
  ])
  await verifyOct('1769.00')
  await call('recordReading', { ...employee, body: reading })
  await verifyOct('1708.00')

  for (const [as, original] of [['employee', 'branch-b'], [archiveEmployee, archiveBranch]]) {
    const target = { ...admin, user: userByLogin(as).user_id }
    await call('adminSetBranchAccess', { ...target, body: { branch_ids: ['missing-ops'] }, status: 400 })
    assert.deepEqual((await call('me', { as })).branch_ids, [original])
    await call('adminSetBranchAccess', { ...target, body: { branch_ids: [branch] } })
    assert.deepEqual((await call('me', { as })).branch_ids, [branch])
    assert.deepEqual((await call('branches', { as })).map((item) => item.branch_id), [branch])
    await call('branch', { as, branch })
    await call('branch', { as, branch: original, status: 403 })
    if (as === 'employee') await enterOnboardingReadings()
    await call('adminSetBranchAccess', { ...target, body: { branch_ids: [] } })
  }
}

if (!afterRestart) await runWorkflow()
await verifyRevocations()
await verifySavedRecords()
console.log(afterRestart
  ? 'После перезапуска сохранены карточка, справочники, тарифы, приборы и расчёты. Права остаются отозванными.'
  : 'Администрирование и путь нового объекта от четырёх приборов до расчёта и выгрузки проверены.')
