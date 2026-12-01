export const kinds = {
  ops: 'ОПС',
  office: 'Офис',
  warehouse: 'Склад',
  sorting_center: 'Сортировочный центр',
  logistics_center: 'Логистический центр',
}

export const kindShortLabels = {
  ops: 'ОПС',
  office: 'Офис',
  warehouse: 'Склад',
  sorting_center: 'Сорт.',
  logistics_center: 'Логист.',
}

export function indexTone(index) {
  if (index == null) return 'missing'
  if (Number(index) <= 100) return 'efficient'
  return Number(index) <= electricityAlertIndex ? 'elevated' : 'excess'
}

export function indexSeverity(index) {
  if (index == null) return 'secondary'
  if (Number(index) <= 100) return 'success'
  return Number(index) <= electricityAlertIndex ? 'warn' : 'danger'
}
import { electricityAlertIndex } from '../analytics/electricityDeviations'


export function withElectricityDeviations(report, objectReport, current, previous) {
  const entries = objectReport.rows.map((row) => {
    const now = current[row.branch_id]
    return {
      row,
      current: now?.index != null ? now : null,
      previous: previous[row.branch_id],
      status: now?.status,
    }
  })

  const groups = new Map()
  for (const entry of entries) {
    const row = entry.row
    const key = report.level === 'region' ? row.region_id : row.city_id
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key).push(entry)
  }

  const objects = entries.map((entry) => ({
    ...entry.row,
    ...electricityTotals([entry]),
    deviationStatus: entry.status,
  }))
  const rows = report.level === 'object'
    ? objects
    : report.rows.map((row) => ({
      ...row,
      ...electricityTotals(groups.get(row.id) || []),
    }))
  return {
    report: {
      ...report,
      rows,
      summary: { ...report.summary, ...electricityTotals(entries) },
      problems: objects.filter((row) => row.anomaly_count > 0),
    },
    objects,
  }
}

function electricityTotals(entries) {
  let actual = 0, expected = 0, anomalies = 0, assessed = 0
  let priced = 0, excess = 0
  let comparable = 0, pairedActual = 0, pairedExpected = 0, priorActual = 0, priorExpected = 0
  for (const { current, previous } of entries) {
    if (!current) continue
    assessed++
    actual += Number(current.actual_kwh)
    expected += Number(current.expected_kwh)
    if (Number(current.index) > electricityAlertIndex) {
      anomalies++
      if (current.excess_cost_rub != null) {
        priced++
        excess += Number(current.excess_cost_rub)
      }
    }
    if (previous?.index != null) {
      comparable++
      pairedActual += Number(current.actual_kwh)
      pairedExpected += Number(current.expected_kwh)
      priorActual += Number(previous.actual_kwh)
      priorExpected += Number(previous.expected_kwh)
    }
  }
  return {
    index: entries.length === 1 ? entries[0].current?.index ?? null : expected > 0 ? 100 * actual / expected : null,
    actual_kwh: assessed ? actual : null,
    expected_kwh: assessed ? expected : null,
    excess_cost_rub: priced ? excess : null,
    assessed_count: assessed,
    anomaly_count: anomalies,
    priced_anomaly_count: priced,
    comparable_count: comparable,
    index_change: comparable ? 100 * (pairedActual / pairedExpected - priorActual / priorExpected) : null,
  }
}
