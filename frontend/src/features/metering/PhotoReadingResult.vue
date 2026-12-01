<script setup>
import { number, unitLabel } from '../../api'

defineProps(['reading'])
</script>

<template>
  <div class="photo-result">
    <p class="photo-success" role="status">Фото принято · Демо-результат</p>
    <dl>
      <div class="photo-result-value"><dt>Показание</dt><dd>{{ number(reading.value, 6) }} <small>{{ unitLabel(reading.unit) }}</small></dd></div>
      <div><dt>Счётчик</dt><dd>{{ reading.meter_id }}</dd></div>
      <div><dt>Дата замера</dt><dd><time :datetime="reading.reading_date">{{ reading.reading_date.split('-').reverse().join('.') }}</time></dd></div>
    </dl>
    <p>Учебное значение для демонстрации. В журнал показаний ничего не записано.</p>
  </div>
</template>
