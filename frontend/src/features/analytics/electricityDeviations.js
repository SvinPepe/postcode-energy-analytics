import { api, number } from '../../api'

export const electricityAlertIndex = 120

export function loadElectricityDeviations(period, options) {
  const query = new URLSearchParams({ period })
  return api(`/analytics/electricity-deviations?${query}`, options)
}

export function electricityDeviationLabel(index) {
  const deviation = Number(index) - 100
  return `${deviation > 0 ? '+' : ''}${number(deviation === 0 ? 0 : deviation)}%`
}

export function electricityDeviationStatus(status) {
  switch (status) {
    case 'unconfirmed_zero': return 'Нужна сверка нуля'
    case 'confirmed_zero': return 'Подтверждён простой'
    case 'missing_usage': return 'Нет данных за месяц'
    case 'insufficient_baseline': return 'Не хватает истории за год'
    case 'extrapolated': return 'Условия вне базы'
    default: return 'Недостаточно данных'
  }
}
