import assert from 'node:assert/strict'
import { call, tokens } from './smoke-client.mjs'

// Only chat history is changed; use a dedicated local Compose project.
for (const as of ['network-federal', 'network-city']) {
  tokens[as] = (await call('login', { body: { login: as, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' } })).data.token
  const chat = await call('createAssistantChat', { as })
  try {
    const context = { section: 'Сеть', region_id: '66', city_id: '66-ekb', kind: 'sorting_center', resource_id: 'EL', period: '2026-10' }
    const reply = await call('assistantChatAsk', { as, chat: chat.id, body: { question: 'Какие объекты проверить?', model: 'local', context } })
    const source = reply.sources.find(s => s.id === 'network')
    assert.equal(source.data.usage.length, 2)
    assert.ok(source.data.usage.every(u => u.branch_id.startsWith('NET-66-EKB-SORT-')))
    assert.ok(source.data.alerts.every(a => a.branch_id.startsWith('NET-66-EKB-SORT-')))
    if (as === 'network-city') {
      context.city_id = '66-ntg'
      const empty = await call('assistantChatAsk', { as, chat: chat.id, body: { question: 'Проверить выборку', model: 'local', context } })
      assert.deepEqual(empty.sources.find(s => s.id === 'network').data.usage, [])
      assert.deepEqual(empty.sources.find(s => s.id === 'network').data.alerts, [])
      context.branch_id = 'NET-66-NTG-SORT-01'
      await call('assistantChatAsk', { as, chat: chat.id, body: { question: 'Чужой объект', model: 'local', context }, status: 403 })
    }
  } finally { await call('deleteAssistantChat', { as, chat: chat.id }) }
}
console.log('Помощник: регион/город/тип, пустая выборка и запрет чужого объекта проверены.')
