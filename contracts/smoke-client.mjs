import assert from 'node:assert/strict'
import { operations, request, response } from './validation.mjs'

export const base = process.env.API_URL || 'http://127.0.0.1:8080/api/v1'
export const tokens = {}

export async function call(id, { as, body, period, query, status = 200, ...params } = {}) {
  const op = operations.get(id)
  const path = op.path.replace(/\{(\w+)\}/g, (_, name) => {
    assert.ok(params[name], `Нет параметра ${name} для ${id}`)
    return encodeURIComponent(params[name])
  })
  const url = new URL(base + path)
  if (period) {
    url.searchParams.set('resource_id', 'water')
    url.searchParams.set('period', period)
  }
  for (const [key, value] of Object.entries(query || {})) url.searchParams.set(key, value)
  const csv = id === 'importReadings' || id === 'importReadingsReport'
  if (body !== undefined && !csv) request(id, body)
  const headers = as ? { Authorization: 'Bearer ' + tokens[as] } : {}
  if (body !== undefined) headers['Content-Type'] = csv ? 'text/csv' : 'application/json'
  const res = await fetch(url, {
    method: op.method,
    headers,
    body: csv ? body : JSON.stringify(body),
  })
  const data = await res.json()
  assert.equal(
    res.status,
    status,
    op.method + ' ' + url.pathname + ' ' + JSON.stringify(id === 'login' ? 'login' : data),
  )
  if (op.responses[status]?.content) response(id, data, status)
  return data
}
