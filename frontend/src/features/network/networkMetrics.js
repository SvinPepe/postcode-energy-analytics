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
  return Number(index) <= 120 ? 'elevated' : 'excess'
}

export function indexSeverity(index) {
  if (index == null) return 'secondary'
  if (Number(index) <= 100) return 'success'
  return Number(index) <= 120 ? 'warn' : 'danger'
}
