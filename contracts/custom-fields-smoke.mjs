import assert from 'node:assert/strict'
import { readFile, writeFile } from 'node:fs/promises'
import { base, call, tokens } from './smoke-client.mjs'

const endpoint = new URL(base)
assert.ok(
  endpoint.protocol === 'http:' &&
    ['127.0.0.1', 'localhost'].includes(endpoint.hostname) &&
    Boolean(endpoint.port) &&
    endpoint.port !== '8080' &&
    endpoint.pathname === '/api/v1',
  'run custom-field mutations only on an isolated local API_URL (127.0.0.1/localhost with a non-8080 port)',
)
for (const as of ['admin', 'employee', 'head', 'manager']) tokens[as] = (await call('login', { body: { login: as, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' } })).data.token
const stateFile = new URL('../.local/custom-fields-smoke.json', import.meta.url)
const branch = 'branch-b'
const samples = [
  { field_id: 'qa.custom.text', label: 'Контрольный комментарий', value_type: 'text', value: '  Осмотр выполнен  ' },
  { field_id: 'qa.custom.number', label: 'Контрольное точное число', value_type: 'number', value: '9007199254740993.01' },
  { field_id: 'qa.custom.date', label: 'Контрольная дата', value_type: 'date', value: '2028-02-29' },
  { field_id: 'qa.custom.boolean', label: 'Контрольный признак', value_type: 'boolean', value: false },
]
const fields = as => call('branchCustomFields', { as, branch })
const set = (sample, value, as = 'employee', status = 200) => call('saveCustomFieldValue', { as, branch, field: sample.field_id, body: { value }, status })
const afterRestart = process.argv.includes('--after-restart')
if (!afterRestart) {
  const imported = await call('branchCustomFields', { as: 'admin', branch: 'OPS-47-005' })
  const catalog = await call('catalog', { as: 'admin' })
  for (const { value, ...definition } of samples) {
    const existing = catalog.custom_fields.find(f => f.field_id === definition.field_id)
    if (existing) assert.deepEqual(existing, definition, 'test code collided with another definition')
    else await call('createCustomFieldDefinition', { as: 'admin', body: definition, status: 201 })
    await set(definition, value)
  }
  await call('createCustomFieldDefinition', { as: 'employee', body: { field_id: 'denied', label: 'Нет прав', value_type: 'text' }, status: 403 })
  await call('createCustomFieldDefinition', { as: 'admin', body: { field_id: samples[0].field_id, label: samples[0].label, value_type: 'text' }, status: 409 })
  await call('branchCustomFields', { as: 'employee', branch: 'branch-a', status: 403 })
  await call('saveCustomFieldValue', { as: 'employee', branch: 'branch-a', field: samples[0].field_id, body: { value: 'чужое' }, status: 403 })
  await set(samples[0], 'нет прав', 'manager', 403)
  await call('saveCustomFieldValue', { as: 'head', branch: 'branch-a', field: samples[0].field_id, body: { value: 'Отдельное значение А' } })
  await set(samples[2], '2026-02-29', 'employee', 400)
  await set(samples[3], 'false', 'employee', 400)
  await set(samples[1], '1e9999999', 'employee', 400)
  const zero = await set(samples[1], 0)
  assert.equal(zero.value, '0')
  await set(samples[1], samples[1].value)
  assert.equal((await set(samples[3], null)).value, null)
  assert.equal((await set(samples[3], false)).value, false)
  assert.equal((await set(samples[0], '')).value, '')
  await set(samples[0], samples[0].value)
  await call('updateCustomFieldDefinition', { as: 'admin', field: samples[0].field_id, body: { label: 'Новая подпись', value_type: 'number' }, status: 400 })
  await call('updateCustomFieldDefinition', { as: 'admin', field: samples[0].field_id, body: { label: 'Временная подпись', value_type: 'text' } })
  assert.equal((await fields('employee')).find(f => f.field_id === samples[0].field_id).value, samples[0].value)
  await call('updateCustomFieldDefinition', { as: 'admin', field: samples[0].field_id, body: { label: samples[0].label, value_type: 'text' } })
  const originalIDs = new Set(imported.map(f => f.field_id))
  const after = (await call('branchCustomFields', { as: 'admin', branch: 'OPS-47-005' })).filter(f => originalIDs.has(f.field_id))
  assert.deepEqual(after, imported, 'imported fields were changed')
  await writeFile(stateFile, JSON.stringify({ samples, imported }, null, 2))
} else {
  const state = JSON.parse(await readFile(stateFile, 'utf8'))
  assert.deepEqual(state.samples, samples)
  const originalIDs = new Set(state.imported.map(f => f.field_id))
  const after = (await call('branchCustomFields', { as: 'admin', branch: 'OPS-47-005' })).filter(f => originalIDs.has(f.field_id))
  assert.deepEqual(after, state.imported)
}
for (const as of ['employee', 'manager', 'admin']) {
  const current = await fields(as)
  for (const sample of samples) assert.deepEqual(current.find(f => f.field_id === sample.field_id), sample)
}
console.log('Пользовательские поля: четыре типа, точность, 0/false/null, права, импорт и ' + (afterRestart ? 'перезапуск проверены.' : 'изменение подписи проверены.'))
