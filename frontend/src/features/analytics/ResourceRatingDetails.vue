<script setup>
import { money, number, resourceTitle, unitLabel } from '../../api'
import { electricityDeviationLabel, electricityDeviationStatus } from './electricityDeviations'

defineProps({ rating: Object, baselineYear: Number, referencePrices: Array })

function resourceStatus(status) {
  if (status === 'no_reference_price') return 'Нет фиксированной цены'
  if (status === 'incompatible_unit') return 'Несопоставимая единица'
  if (status === 'incomplete_current_data') return 'Неполные данные за месяц'
  return electricityDeviationStatus(status)
}

function volume(value, resource) {
  return value == null ? '—' : `${number(value, 3)} ${unitLabel(resource.unit, resource.resource_id)}`
}
</script>

<template>
  <section class="rating-detail" aria-label="Отклонение от ожидаемого расхода">
    <div v-if="rating.index != null">
      <h3>{{ electricityDeviationLabel(rating.index) }} к ожидаемому расходу</h3>
      <p>В фиксированных ценах · факт {{ money(rating.actual_reference_value) }} / ожидание {{ money(rating.expected_reference_value) }}.</p>
    </div>
    <p v-else>Для общей оценки нужен прогноз по каждому ресурсу объекта.</p>
    <div class="table-wrap">
      <table class="rating-detail-table" aria-label="Разбор по ресурсам">
        <thead>
          <tr><th scope="col">Ресурс</th><th scope="col">Факт</th><th scope="col">Ожидалось</th><th scope="col">Отклонение</th></tr>
        </thead>
        <tbody>
          <tr v-for="item in rating.resources" :key="item.resource_id">
            <th scope="row">{{ resourceTitle(item.resource_id) }}</th>
            <td>{{ volume(item.quantity, item) }}</td>
            <td>{{ volume(item.expected_quantity, item) }}</td>
            <td>{{ item.status === 'assessed' ? electricityDeviationLabel(item.index) : resourceStatus(item.status) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <details>
      <summary>Как рассчитано отклонение</summary>
      <p>Прогноз строится на данных за {{ baselineYear }} год с учётом погоды и режима работы там, где они влияют на ресурс.</p>
      <p>Факт и прогноз приводятся к одним и тем же ценам. Процент показывает разницу между этими суммами относительно прогноза. Цены взяты из демоданных и одинаковы для всех периодов и объектов.</p>
      <ul>
        <li v-for="price in referencePrices" :key="price.resource_id">
          {{ resourceTitle(price.resource_id) }} · {{ money(price.rate) }}/{{ unitLabel(price.unit, price.resource_id) }}
        </li>
      </ul>
    </details>
  </section>
</template>

<style scoped>
.rating-detail {
  display: grid;
  gap: 14px;
}
.rating-detail-table {
  width: 100%;
  min-width: 430px;
  border-collapse: collapse;
}
.rating-detail-table th,
.rating-detail-table td {
  border-bottom: 1px solid var(--stroke);
  padding: 12px;
  text-align: left;
  font-size: 13px;
}
.rating-detail-table thead {
  background: var(--surface-soft);
}
.rating-detail summary {
  color: var(--accent);
  cursor: pointer;
  font-weight: 600;
}
</style>
