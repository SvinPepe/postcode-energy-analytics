import test from 'node:test'
import assert from 'node:assert/strict'
import {
  api,
  clarificationForCalculation,
  diffDecimal,
  compareDecimal,
  prevPeriod,
  shiftPeriod,
  isExternalUrl,
  resourceTitle,
  unitLabel,
  periodQuery,
  noMetersMessage,
  setCatalog,
  number,
  formatTextNumbers,
} from './api.js'

test('clarification confirmations only apply to the confirmed calculation', () => {
  const key = { resource_id: 'water', period: '2026-10' }
  for (const status of ['confirmed_zero', 'confirmed_context']) {
    const row = { ...key, status, calculation_id: 'original' }
    assert.equal(clarificationForCalculation([row], { ...key, calculation_id: 'original' }), row)
    assert.equal(clarificationForCalculation([row], { ...key, calculation_id: 'corrected' }), null)
    assert.equal(clarificationForCalculation([row], key), null)
  }
  const open = { ...key, status: 'open', calculation_id: 'original' }
  assert.equal(clarificationForCalculation([open], { ...key, calculation_id: 'corrected' }), open)
  assert.equal(clarificationForCalculation([open], { ...key, period: '2026-11' }), null)
})

test('diffDecimal and compareDecimal avoid float drift', () => {
  assert.equal(diffDecimal('1149.12', '1096.20'), '52.92')
  assert.equal(diffDecimal('10', '12.5'), '-2.5')
  assert.equal(diffDecimal('10.00', '10'), '0')
  assert.equal(compareDecimal('1149.12', '1096.20'), 1)
  assert.equal(compareDecimal('19.0', '19'), 0)
  assert.equal(compareDecimal('19', '20'), -1)
})

test('prevPeriod and shiftPeriod handle year wrap and invalid input', () => {
  assert.equal(prevPeriod('2026-10'), '2026-09')
  assert.equal(prevPeriod('2026-01'), '2025-12')
  assert.equal(shiftPeriod('2026-10', -5), '2026-05')
  assert.equal(shiftPeriod('2026-02', -3), '2025-11')
  assert.equal(prevPeriod('invalid'), '')
})

test('isExternalUrl, resourceTitle, and periodQuery', () => {
  assert.equal(isExternalUrl('https://www.mos.ru/doc.pdf'), true)
  assert.equal(isExternalUrl('synthetic'), false)
  assert.equal(resourceTitle('water'), 'Питьевая вода')
  assert.equal(resourceTitle('EL'), 'Электроэнергия')
  assert.equal(periodQuery('2026-10'), '?resource_id=water&period=2026-10')
  setCatalog({ resources: [{ resource_id: 'HEAT', name: 'Тепловая энергия' }] })
  assert.equal(resourceTitle('HEAT'), 'Тепловая энергия')
  assert.equal(resourceTitle('water'), 'Питьевая вода')
})

test('number and formatTextNumbers cap display precision to 2 decimals by default', () => {
  assert.equal(number('9.656655'), '9,66')
  assert.equal(number('1240.125', 6), '1\u00a0240,125')
  assert.equal(
    formatTextNumbers('Проверка подтвердит устранимый расход 1.6663454545454545 м³ ежемесячно.'),
    'Проверка подтвердит устранимый расход 1,67 м³ ежемесячно.',
  )
  assert.equal(unitLabel('kWh'), 'кВт·ч')
  assert.equal(unitLabel('', 'EL'), 'кВт·ч')
  assert.equal(
    formatTextNumbers('Расход 20811.17 kWh и 12.505 Gcal в месяц.'),
    'Расход 20811.17 кВт·ч и 12,51 Гкал в месяц.',
  )
})

test('api handles 204, non-JSON error responses, and JSON responses', async () => {
  const originalFetch = globalThis.fetch
  try {
    globalThis.fetch = async () => new Response(null, { status: 204 })
    assert.equal(await api('/branches/branch-a/photos/1', { method: 'DELETE' }), null)

    globalThis.fetch = async () =>
      new Response('Bad Gateway', {
        status: 502,
        headers: { 'Content-Type': 'text/plain' },
      })
    await assert.rejects(
      () => api('/me'),
      (err) => err.message === 'Ошибка запроса (502)' && err.status === 502,
    )

    globalThis.fetch = async () =>
      Response.json({ message: 'Запись не найдена' }, { status: 404 })
    await assert.rejects(
      () => api('/branches/OPS-23-001/calculation'),
      (err) => err.message === 'Запись не найдена' && err.status === 404,
    )
    assert.equal(
      noMetersMessage(),
      'У отделения нет приборов учёта по ресурсу «Питьевая вода».',
    )

    globalThis.fetch = async () =>
      new Response('<html>not json</html>', {
        status: 200,
        headers: { 'Content-Type': 'text/html' },
      })
    await assert.rejects(
      () => api('/me'),
      (err) => err.message === 'Сервер вернул некорректный JSON',
    )
  } finally {
    globalThis.fetch = originalFetch
  }
})
