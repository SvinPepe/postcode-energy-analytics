export const kinds = {
  ops: 'ОПС',
  office: 'Офис',
  warehouse: 'Склад',
  sorting_center: 'Сортировочный центр',
  logistics_center: 'Логистический центр',
}

export function indexTone(index) {
  if (index == null) return 'missing'
  if (Number(index) <= 100) return 'efficient'
  return Number(index) <= 120 ? 'elevated' : 'excess'
}
