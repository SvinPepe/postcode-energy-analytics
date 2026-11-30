import assert from 'node:assert/strict'
import { response, request } from './validation.mjs'

// Writes only isolated test chat history, never works/readings or AI settings.
const base = process.env.API_URL || 'http://127.0.0.1:18081/api/v1'
const tokens = {}
async function call(path, who, method = 'GET', body, status = 200) {
  const res = await fetch(base + path, { method, headers: { 'Content-Type': 'application/json', ...(tokens[who] ? { Authorization: 'Bearer ' + tokens[who] } : {}) }, body: body === undefined ? undefined : JSON.stringify(body) })
  const data = await res.json()
  assert.equal(res.status, status, `${method} ${path}: ${JSON.stringify(data)}`)
  return data
}
for (const who of ['employee', 'manager']) tokens[who] = (await call('/login', null, 'POST', { login: who, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' })).data.token
const chat = response('createAssistantChat', await call('/assistant/chats', 'employee', 'POST'))
const path = '/assistant/chats/' + chat.id
try {
  const body = request('assistantChatAsk', { question: 'Покажи расход воды', model: 'local', context: { section: 'Учёт', branch_id: 'branch-b', resource_id: 'water', period: '2026-10' } })
  response('assistantChatAsk', await call(path + '/messages', 'employee', 'POST', body))
  const all = await call(path + '/messages', 'employee', 'POST', { question: 'Проверь все ресурсы', model: 'local', context: { section: 'Реестр', period: '2026-10' } })
  response('assistantChatAsk', all)
  assert.equal(all.conversation_id, chat.id)
  assert.ok(all.sources.some(s => s.id === 'network'))
  const encoded = JSON.stringify(all.sources)
  assert.ok(!encoded.includes('branch-a'), 'employee network leaked another branch')
  await call(path, 'manager', 'GET', undefined, 404)
  await call(path, 'manager', 'DELETE', undefined, 404)
  await call(path + '/messages', 'employee', 'POST', { question: 'Проверка', model: 'local', context: { branch_id: 'branch-a', period: '2026-10' } }, 403)
  await call('/assistant/conversations', 'employee', 'DELETE')
  tokens.employee = (await call('/login', null, 'POST', { login: 'employee', password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' })).data.token
  const restored = response('assistantChat', await call(path, 'employee'))
  assert.equal(restored.turns.length, 2)
  assert.equal(restored.turns[0].reply.sources[0].context.branch_id, 'branch-b')
  response('renameAssistantChat', await call(path, 'employee', 'PATCH', request('renameAssistantChat', { title: 'Проверка воды и ресурсов' })))
  const res = await fetch(base + path + '/messages?stream=1', { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + tokens.employee }, body: JSON.stringify(body) })
  const events = (await res.text()).split('\n').filter(s => s.startsWith('data: ')).map(s => JSON.parse(s.slice(6)))
  assert.ok(events.some(e => e.type === 'done'), 'SSE failed')
  response('assistantChatAsk', events.find(e => e.type === 'done').data)
  assert.ok(response('assistantChats', await call('/assistant/chats', 'employee')).some(c => c.id === chat.id))
} finally { await call(path, 'employee', 'DELETE') }
await call(path, 'employee', 'GET', undefined, 404)
console.log('Чаты: контракт, права, все ресурсы, повторный вход, источники и SSE проверены.')
