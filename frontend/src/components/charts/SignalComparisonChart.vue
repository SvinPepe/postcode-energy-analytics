<script setup>
import { computed } from 'vue'
import { money, number } from '../../api'

const props = defineProps({
  unit: { type: String, default: '' },
  actualLabel: { type: String, default: 'Факт' },
  actualQuantity: { type: [String, Number], default: null },
  previousLabel: { type: String, default: 'Прошлый месяц' },
  previousQuantity: { type: [String, Number], default: null },
  signals: { type: Array, default: () => [] },
})

/** Normalizes actual, previous period, and analytical signals into comparable chart bars. */
const bars = computed(() => {
  const list = []
  if (props.previousQuantity !== null && props.previousQuantity !== undefined) {
    list.push({
      key: 'prev',
      label: props.previousLabel,
      value: Number(props.previousQuantity),
      tone: 'muted',
      meta: 'Предыдущий период',
    })
  }
  if (props.actualQuantity !== null && props.actualQuantity !== undefined) {
    const hasOverrun = props.signals.some((s) => Number(s.excess_quantity) > 0)
    list.push({
      key: 'actual',
      label: props.actualLabel,
      value: Number(props.actualQuantity),
      tone: hasOverrun ? 'danger' : 'primary',
      meta: 'Текущий расчёт',
    })
  }
  for (const s of props.signals) {
    list.push({
      key: s.basis,
      label: s.basis === 'own_history' ? 'Ориентир: история' : 'Ориентир: аналоги',
      value: Number(s.expected_quantity),
      tone: 'reference',
      meta:
        Number(s.excess_quantity) > 0
          ? `+${number(s.excess_quantity, 2)} ${props.unit} (${money(s.excess_cost_rub)})`
          : 'В пределах ориентира',
    })
  }
  return list.filter((b) => !Number.isNaN(b.value))
})

const maxValue = computed(() => Math.max(...bars.value.map((b) => Math.max(0, b.value)), 1))
const actualX = computed(() => {
  const actual = bars.value.find((b) => b.key === 'actual')
  return actual ? Math.min(100, Math.max(0, (actual.value / maxValue.value) * 100)) : null
})
</script>

<template>
  <div class="signal-chart" v-if="bars.length">
    <div class="signal-chart-head">
      <h3>Сопоставление расхода и ориентиров</h3>
      <small>Единица измерения: {{ unit || 'ед.' }}</small>
    </div>
    <div class="signal-rows">
      <div v-for="bar in bars" :key="bar.key" class="signal-row">
        <div class="signal-row-top">
          <span class="signal-label">{{ bar.label }}</span>
          <span class="signal-meta">
            <strong>{{ number(bar.value, 2) }} {{ unit }}</strong>
            <small v-if="bar.meta">{{ bar.meta }}</small>
          </span>
        </div>
        <div class="signal-track" aria-hidden="true">
          <div
            class="signal-bar"
            :class="bar.tone"
            :style="{ width: Math.max(2, (Math.max(0, bar.value) / maxValue) * 100) + '%' }"
          />
          <span
            v-if="actualX !== null && bar.key !== 'actual'"
            class="actual-marker"
            :style="{ left: actualX + '%' }"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.signal-chart {
  padding: 16px;
  border: 1px solid var(--stroke);
  border-radius: 14px;
  background: var(--surface-soft);
  margin: 14px 0;
}
.signal-chart-head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: baseline;
  gap: 8px;
  margin-bottom: 12px;
}
.signal-chart-head h3 {
  margin: 0;
  font-size: 15px;
}
.signal-rows {
  display: grid;
  gap: 11px;
}
.signal-row-top {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: baseline;
  gap: 6px 12px;
  margin-bottom: 5px;
}
.signal-label {
  font-size: 13.5px;
  font-weight: 600;
}
.signal-meta {
  display: flex;
  align-items: baseline;
  gap: 8px;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.signal-meta small {
  display: inline;
  font-size: 12px;
}
.signal-track {
  position: relative;
  height: 10px;
  border-radius: 999px;
  background: #e7eaf6;
  overflow: visible;
}
.signal-bar {
  height: 100%;
  border-radius: 999px;
}
.signal-bar.primary {
  background: var(--action);
}
.signal-bar.danger {
  background: #c9304d;
}
.signal-bar.muted {
  background: #8c96b8;
}
.signal-bar.reference {
  background: #207d57;
}
.actual-marker {
  position: absolute;
  top: -2px;
  bottom: -2px;
  width: 0;
  border-left: 1.5px dashed rgba(21, 29, 74, .55);
  pointer-events: none;
}
</style>
