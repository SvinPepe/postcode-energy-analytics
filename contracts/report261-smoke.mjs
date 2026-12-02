import assert from 'node:assert/strict'

const base = process.env.API_URL
assert.ok(base, 'set API_URL explicitly for report acceptance')
const period = '2026-10'
async function json(path, token, body) {
  const res = await fetch(base + path, { method: body ? 'POST' : 'GET', headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) }, body: body ? JSON.stringify(body) : undefined })
  assert.equal(res.status, 200, path)
  return res.json()
}
async function login(login) { return (await json('/login', null, { login, password: process.env.DEMO_PASSWORD || 'PostCode-demo1!' })).data.token }
const admin = await login('admin'), employee = await login('employee')
function csv(text) {
  const rows = []; let row = [], field = '', quoted = false
  text = text.replace(/^\uFEFF/, '')
  for (let i = 0; i < text.length; i++) {
    const c = text[i]
    if (c === '"') { if (quoted && text[i + 1] === '"') { field += '"'; i++ } else quoted = !quoted }
    else if (!quoted && (c === ';' || c === '\n')) { row.push(field); field = ''; if (c === '\n') { rows.push(row); row = [] } }
    else if (c !== '\r' || quoted) field += c
  }
  if (field || row.length) rows.push([...row, field])
  assert.equal(quoted, false)
  return rows
}
async function consumption(token, extra = '') {
  const res = await fetch(`${base}/analytics/report-261fz?period=${period}&format=csv&section=consumption${extra}`, { headers: { Authorization: 'Bearer ' + token } })
  assert.equal(res.status, 200)
  const [headers, ...rows] = csv(await res.text())
  return rows.map(row => Object.fromEntries(headers.map((key, i) => [key, row[i]])))
}
const rows = await consumption(admin)
for (const id of ['OPS-24-011', 'NET-66-EKB-SORT-01', 'NET-16-KZN-OPS-02', 'NET-66-NTG-OFF-02']) {
  const expected = await json(`/branches/${id}/efficiency?resource_id=EL&period=${period}`, admin)
  const exported = rows.find(row => row['Код объекта'] === id && row['Ресурс'] === 'Электроэнергия')
  assert.ok(exported, id)
  assert.equal(exported['Индекс расхода к своей истории (EL)'], expected.index == null ? '' : expected.index.replace('.', ','), id)
  assert.ok(exported['Статус оценки EL'], 'missing assessment explanation: ' + id)
}
assert.deepEqual([...new Set((await consumption(employee)).map(row => row['Код объекта']))], ['branch-b'])
assert.deepEqual(await consumption(employee, '&region_id=47'), [])
const xlsx = await fetch(`${base}/analytics/report-261fz?period=${period}&format=xlsx`, { headers: { Authorization: 'Bearer ' + admin } })
assert.equal(xlsx.status, 200)
assert.match(xlsx.headers.get('content-type'), /spreadsheetml/)
assert.equal(Buffer.from(await xlsx.arrayBuffer()).subarray(0, 2).toString(), 'PK')
for (const [query, token, status] of [[`period=${period}`, '', 401], ['period=2026-13', admin, 400], [`period=${period}&format=pdf`, admin, 400]]) {
  const res = await fetch(base + '/analytics/report-261fz?' + query, { headers: token ? { Authorization: 'Bearer ' + token } : {} })
  assert.equal(res.status, status)
}
console.log('Report: current weather index, zero/missing data, CSV/XLSX, role/region scope and invalid requests passed.')
