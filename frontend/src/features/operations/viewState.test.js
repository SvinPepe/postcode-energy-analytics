import assert from 'node:assert/strict'
import { test } from 'node:test'
import { operationsPermission, restoreOperationsView } from './viewState.js'

const context = { role: 'admin', branches: [{ branch_id: 'branch-a' }, { branch_id: 'branch-b' }], branch: 'branch-a', month: '2026-12' }
const snapshot = {
  version: 1, permission: operationsPermission(context.role, context.branches),
  scope: 'branch-b', query: 'Проверка расхода', status: 'assigned', view: 'calendar',
  month: '2027-01', pickedDay: '2027-01-31', sortKey: 'due_date', sortDir: 'desc', page: 2,
}

test('returning to works restores the working slice without restoring forms or action data', () => {
  const restored = restoreOperationsView({ ...snapshot, forms: { result: 'draft' }, selected: 'old-work' }, context)
  assert.equal(restored.scope, 'branch-b')
  assert.equal(restored.query, 'Проверка расхода')
  assert.equal(restored.status, 'assigned')
  assert.equal(restored.view, 'calendar')
  assert.equal(restored.month, '2027-01')
  assert.equal(restored.pickedDay, '2027-01-31')
  assert.equal(restored.sortKey, 'due_date')
  assert.equal(restored.sortDir, 'desc')
  assert.equal(restored.page, 2)
  assert.ok(!('forms' in restored) && !('selected' in restored))
})

test('a role change or revoked branch discards the saved slice; directory ordering does not', () => {
  assert.equal(restoreOperationsView(snapshot, { ...context, role: 'operations' }).query, '')
  assert.equal(restoreOperationsView(snapshot, { ...context, branches: [{ branch_id: 'branch-a' }] }).scope, 'branch-a')
  assert.equal(restoreOperationsView(snapshot, { ...context, branches: [...context.branches].reverse() }).scope, 'branch-b')
  assert.equal(restoreOperationsView({ ...snapshot, scope: 'foreign' }, context).scope, 'branch-a')
})

test('malformed filters and impossible calendar dates do not break the journal', () => {
  for (const pickedDay of ['2027-01-99', '2027-02-01', {}, null]) {
    assert.equal(restoreOperationsView({ ...snapshot, pickedDay }, context).pickedDay, '')
  }
  assert.equal(restoreOperationsView({ ...snapshot, month: '2027-02', pickedDay: '2027-02-31' }, context).pickedDay, '')
  const restored = restoreOperationsView({ ...snapshot, month: ['2027-01'], status: 'unknown', view: '<script>', sortKey: {}, query: [], page: -2 }, context)
  assert.equal(restored.month, '2026-12')
  assert.equal(restored.status, '')
  assert.equal(restored.query, '')
  assert.equal(restored.view, 'journal')
  assert.equal(restored.sortKey, 'urgency')
  assert.equal(restored.page, 1)
  assert.equal(restoreOperationsView(null, context).scope, 'branch-a')
})
