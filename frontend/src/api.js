const base = '/api/v1'

export function authHeaders() {
  const token =
    typeof sessionStorage !== 'undefined'
      ? sessionStorage.getItem('energy.token')
      : null
  return token ? { Authorization: 'Bearer ' + token } : {}
}

async function parseError(res, path) {
  const raw = res.status === 204 ? '' : await res.text()
  let result = null
  if (raw) {
    try {
      result = JSON.parse(raw)
    } catch {
      result = null
    }
  }
  if (res.status === 401 && path !== '/login' && typeof window !== 'undefined') {
    window.dispatchEvent(new Event('session-expired'))
  }
  const error = new Error(
    path === '/login' && res.status < 500
      ? result?.message || 'Проверьте логин и пароль.'
      : result?.message || `Ошибка запроса (${res.status})`,
  )
  error.status = res.status
  throw error
}

export const noMetersMessage = (resourceId = 'water') =>
  `У отделения нет приборов учёта по ресурсу «${resourceTitle(resourceId)}».`

export async function api(path, { method = 'GET', body, csv = false, signal } = {}) {
  const headers = { Accept: 'application/json', ...authHeaders() }
  let payload
  if (body instanceof FormData) {
    payload = body
  } else if (body !== undefined) {
    headers['Content-Type'] = csv
      ? 'text/csv; charset=utf-8'
      : 'application/json'
    payload = csv ? body : JSON.stringify(body)
  }
  const res = await fetch(base + path, {
    method,
    headers,
    body: payload,
    signal,
  })
  if (!res.ok) {
    await parseError(res, path)
  }
  if (res.status === 204) return null
  const raw = await res.text()
  if (!raw) return null
  try {
    return JSON.parse(raw)
  } catch {
    throw new Error('Сервер вернул некорректный JSON')
  }
}

export async function apiBlob(path, { signal } = {}) {
  const res = await fetch(base + path, {
    headers: authHeaders(),
    signal,
  })
  if (!res.ok) {
    await parseError(res, path)
  }
  return res.blob()
}

export const branchPath = (id) => '/branches/' + encodeURIComponent(id)
export const periodQuery = (period, resourceId = 'water') =>
  '?resource_id=' +
  encodeURIComponent(resourceId) +
  '&period=' +
  encodeURIComponent(period)

/** Shifts a YYYY-MM period string by deltaMonths; returns '' for invalid periods. */
export function shiftPeriod(period, deltaMonths) {
  const match = /^([0-9]{4})-(0[1-9]|1[0-2])$/.exec(String(period || ''))
  if (!match) return ''
  const total = Number(match[1]) * 12 + (Number(match[2]) - 1) + deltaMonths
  if (total < 0) return ''
  const year = Math.floor(total / 12)
  const month = (total % 12) + 1
  return `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}`
}

export const prevPeriod = (period) => shiftPeriod(period, -1)

function parseScaled(value) {
  const str = String(value).trim()
  const match = /^(-?)([0-9]+)(?:\.([0-9]+))?$/.exec(str)
  if (!match) throw new Error(`Invalid decimal string: ${value}`)
  const sign = match[1] === '-' ? -1n : 1n
  const intPart = match[2]
  const fracPart = match[3] || ''
  return {
    sign,
    digits: BigInt(intPart + fracPart) * sign,
    scale: fracPart.length,
  }
}

export function diffDecimal(a, b) {
  const da = parseScaled(a)
  const db = parseScaled(b)
  const scale = Math.max(da.scale, db.scale)
  const va = da.digits * 10n ** BigInt(scale - da.scale)
  const vb = db.digits * 10n ** BigInt(scale - db.scale)
  const diff = va - vb
  const neg = diff < 0n
  const abs = neg ? -diff : diff
  if (scale === 0) return (neg ? '-' : '') + abs.toString()
  const s = abs.toString().padStart(scale + 1, '0')
  const whole = s.slice(0, -scale)
  const frac = s.slice(-scale).replace(/0+$/, '')
  return (neg ? '-' : '') + whole + (frac ? '.' + frac : '')
}

export function compareDecimal(a, b) {
  const diff = diffDecimal(a, b)
  if (diff === '0') return 0
  return diff.startsWith('-') ? -1 : 1
}

export const isExternalUrl = (value) =>
  typeof value === 'string' && /^https?:\/\//i.test(value.trim())

const resourceNames = {
  water: 'Питьевая вода',
  EL: 'Электроэнергия',
  el: 'Электроэнергия',
  HEAT: 'Отопление',
  heat: 'Отопление',
  GAS: 'Газ',
  gas: 'Газ',
}

export const resourceTitle = (id) => resourceNames[id] || id || 'Ресурс'

const unitNames = {
  kWh: 'кВт·ч',
  kwh: 'кВт·ч',
  m3: 'м³',
  M3: 'м³',
  Gcal: 'Гкал',
  gcal: 'Гкал',
}

const resourceUnits = {
  EL: 'кВт·ч',
  water: 'м³',
  HEAT: 'Гкал',
  GAS: 'м³',
}

export const unitLabel = (unit, resourceId) => {
  if (!unit) return resourceUnits[resourceId] || ''
  return unitNames[unit] || unit
}

// Names from the server catalog replace the built-in fallbacks above.
export function setCatalog(catalog) {
  for (const r of catalog?.resources || []) {
    resourceNames[r.resource_id] = r.name
    if (r.unit_label) {
      resourceUnits[r.resource_id] = r.unit_label
      if (r.unit) unitNames[r.unit] = r.unit_label
    }
  }
}

/** Formats a numeric value in Russian locale with up to maxDigits fractional digits (default 2). */
export const number = (value, maxDigits = 2) =>
  value == null
    ? 'Нет данных'
    : new Intl.NumberFormat('ru-RU', { maximumFractionDigits: maxDigits }).format(
        Number(value),
      )

/** Rounds long decimal literals (>=3 fractional digits) embedded in backend prose and localizes canonical unit codes. */
export const formatTextNumbers = (text) =>
  typeof text === 'string'
    ? text
        .replace(/\b\d+\.\d{3,}\b/g, (match) => number(match, 2))
        .replace(/(?<![\p{L}\p{N}_])(kWh|kwh|Gcal|m3)(?![\p{L}\p{N}_])/gu, (unit) => unitLabel(unit))
    : text

export const money = (value) =>
  value == null
    ? 'Нет точной суммы'
    : new Intl.NumberFormat('ru-RU', {
        style: 'currency',
        currency: 'RUB',
      }).format(Number(value))

export function clarificationForCalculation(rows, { resource_id, period, calculation_id }) {
  return rows.find((row) => {
    if (row.resource_id !== resource_id || row.period !== period) return false
    if (row.status === 'confirmed_zero' || row.status === 'confirmed_context') {
      return Boolean(calculation_id) && row.calculation_id === calculation_id
    }
    return true
  }) || null
}

export const roles = {
  federal_manager: 'Федеральный менеджер',
  city_manager: 'Городской менеджер',
  employee: 'Сотрудник отделения',
  branch_manager: 'Ответственный за объект',
  regional_manager: 'Региональный менеджер',
  operations: 'Служба эксплуатации',
  admin: 'Администратор',
}
