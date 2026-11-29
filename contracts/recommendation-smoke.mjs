import assert from 'node:assert/strict'
import { call, tokens } from './smoke-client.mjs'
import { example } from './validation.mjs'

const live = process.argv.includes('--live')
const revoke = process.argv.includes('--revoke')
for (const login of revoke ? ['manager', 'admin'] : ['manager']) {
  const session = await call('login', {
    body: { login, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' },
  })
  tokens[login] = session.data.token
}

const params = { as: 'manager', branch: 'branch-b', period: '2026-10' }
const [card] = await call('alerts', params)
assert.equal(card.actual_quantity, '28')
assert.deepEqual(card.signals.map((signal) => signal.expected_quantity), ['20', '23'])
assert.equal(card.priority_rub, '302.40')

const fixture = await example('alert-recommendation')
for (const body of [{}, fixture.request]) {
  const result = await call('alertRecommendation', { ...params, body })
  assert.equal(result.source, live ? 'llm' : 'rules')
  if (!live) assert.equal(result.answer, card.recommendation)
}

if (revoke) {
  const manager = await call('me', { as: 'manager' })
  await call('adminSetBranchAccess', {
    as: 'admin',
    user: manager.user_id,
    body: { branch_ids: manager.branch_ids.filter((id) => id !== params.branch) },
  })
  await call('alertRecommendation', { ...params, body: fixture.request, status: 403 })
}
console.log(live ? 'DeepSeek ответил на рекомендацию и уточнение.' : 'Работает рекомендация по правилам.')
if (revoke) console.log('Тот же JWT получил 403 после отзыва доступа к отделению Б.')
