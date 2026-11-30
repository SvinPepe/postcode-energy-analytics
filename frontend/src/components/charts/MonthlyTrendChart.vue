<script setup>
import { computed, ref } from 'vue'
import { money, number } from '../../api'

const props = defineProps({
  items: { type: Array, default: () => [] },
  activePeriod: { type: String, default: '' },
  unit: { type: String, default: '' },
})

const emit = defineEmits(['select'])
const metric = ref('quantity')
const hovered = ref(null)

const shortMonth = (period) => {
  const [, m] = String(period || '').split('-')
  const months = ['Янв', 'Фев', 'Мар', 'Апр', 'Май', 'Июн', 'Июл', 'Авг', 'Сен', 'Окт', 'Ноя', 'Дек']
  const idx = Number(m) - 1
  return idx >= 0 && idx < 12 ? `${months[idx]} ${period.slice(2, 4)}` : period
}

const points = computed(() =>
  props.items.map((item) => {
    const raw = metric.value === 'cost' ? item.cost_rub : item.quantity
    const val = raw === null || raw === undefined ? null : Number(raw)
    return {
      ...item,
      label: shortMonth(item.period),
      val: Number.isNaN(val) ? null : val,
      incomplete: item.coverage !== 'complete' || (metric.value === 'cost' && item.cost_status !== 'complete'),
    }
  }),
)

const hasCost = computed(() => props.items.some((i) => i.cost_rub !== null && i.cost_rub !== undefined))
const maxVal = computed(() => {
  const vals = points.value.map((p) => (p.val !== null ? Math.max(0, p.val) : 0))
  return Math.max(...vals, 1)
})

const plotW = 640
const plotH = 190
const padL = 54
const padR = 16
const padT = 18
const padB = 34
const innerW = plotW - padL - padR
const innerH = plotH - padT - padB

const laidOut = computed(() => {
  const n = Math.max(1, points.value.length)
  const slot = innerW / n
  const barW = Math.min(36, Math.max(12, slot * 0.56))
  return points.value.map((p, idx) => {
    const xCenter = padL + slot * (idx + 0.5)
    const h = p.val !== null ? Math.max(4, (Math.max(0, p.val) / maxVal.value) * innerH) : 0
    return {
      ...p,
      x: xCenter - barW / 2,
      xCenter,
      y: padT + innerH - h,
      w: barW,
      h,
    }
  })
})

const ticks = computed(() => [0, 0.5, 1].map((ratio) => ({
  y: padT + innerH * (1 - ratio),
  value: maxVal.value * ratio,
})))

const linePath = computed(() => {
  const valid = laidOut.value.filter((p) => p.val !== null)
  if (valid.length < 2) return ''
  return valid.map((p, idx) => `${idx === 0 ? 'M' : 'L'} ${p.xCenter} ${p.y}`).join(' ')
})

const activeHover = computed(() => hovered.value || laidOut.value.find((p) => p.period === props.activePeriod) || laidOut.value.at(-1))

function formatVal(val) {
  if (val === null || val === undefined) return 'Нет данных'
  return metric.value === 'cost' ? money(val) : `${number(val)} ${props.unit}`
}
</script>

<template>
  <div class="trend-card" v-if="points.length">
    <div class="trend-head">
      <div>
        <h3>Динамика по месяцам</h3>
        <small v-if="activeHover">
          {{ activeHover.period }}:
          <strong>{{ formatVal(activeHover.val) }}</strong>
          <span v-if="activeHover.incomplete"> · неполные данные</span>
        </small>
      </div>
      <div class="trend-toggle" role="group" aria-label="Показатель графика">
        <button
          type="button"
          :aria-pressed="metric === 'quantity'"
          @click="metric = 'quantity'"
        >
          Расход ({{ unit || 'ед.' }})
        </button>
        <button
          v-if="hasCost"
          type="button"
          :aria-pressed="metric === 'cost'"
          @click="metric = 'cost'"
        >
          Стоимость (₽)
        </button>
      </div>
    </div>

    <div class="trend-svg-wrap">
      <svg :viewBox="`0 0 ${plotW} ${plotH}`" class="trend-svg" role="img" aria-label="График динамики расхода и стоимости по месяцам">
        <g v-for="t in ticks" :key="t.y">
          <line :x1="padL" :x2="plotW - padR" :y1="t.y" :y2="t.y" class="grid-line" />
          <text :x="padL - 8" :y="t.y + 4" text-anchor="end" class="axis-label">
            {{ metric === 'cost' ? Math.round(t.value) : number(Math.round(t.value * 10) / 10) }}
          </text>
        </g>

        <path v-if="linePath" :d="linePath" class="trend-line" />

        <g
          v-for="p in laidOut"
          :key="p.period"
          class="bar-group"
          tabindex="0"
          role="button"
          :aria-label="`${p.period}: ${formatVal(p.val)}`"
          @mouseenter="hovered = p"
          @mouseleave="hovered = null"
          @focus="hovered = p"
          @blur="hovered = null"
          @click="emit('select', p.period)"
          @keydown.enter.prevent="emit('select', p.period)"
        >
          <rect
            :x="p.x - 4"
            :y="padT"
            :width="p.w + 8"
            :height="innerH"
            fill="transparent"
          />
          <rect
            v-if="p.val !== null"
            :x="p.x"
            :y="p.y"
            :width="p.w"
            :height="p.h"
            rx="5"
            class="trend-bar"
            :class="{
              active: p.period === activePeriod,
              incomplete: p.incomplete,
            }"
          />
          <text
            v-else
            :x="p.xCenter"
            :y="padT + innerH - 8"
            text-anchor="middle"
            class="missing-dot"
          >—</text>
          <circle
            v-if="p.val !== null"
            :cx="p.xCenter"
            :cy="p.y"
            r="3.5"
            class="trend-dot"
            :class="{ active: p.period === activePeriod }"
          />
          <text
            :x="p.xCenter"
            :y="plotH - 10"
            text-anchor="middle"
            class="x-label"
            :class="{ active: p.period === activePeriod }"
          >
            {{ p.label }}
          </text>
        </g>
      </svg>
    </div>
  </div>
</template>

<style scoped>
.trend-card {
  padding: 16px 18px;
  border: 1px solid var(--stroke);
  border-radius: 14px;
  background: var(--surface-tint);
  margin-bottom: 18px;
}
.trend-head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 10px 16px;
  margin-bottom: 10px;
}
.trend-head h3 {
  margin: 0 0 2px;
}
.trend-head small strong {
  color: var(--accent);
}
.trend-toggle {
  display: inline-flex;
  gap: 4px;
  padding: 3px;
  border: 1px solid var(--stroke);
  border-radius: 10px;
  background: var(--surface);
}
.trend-toggle button {
  padding: 6px 11px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--muted);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.trend-toggle button[aria-pressed='true'] {
  background: var(--blue-selected);
  color: var(--accent);
}
.trend-svg-wrap {
  width: 100%;
  overflow-x: auto;
}
.trend-svg {
  display: block;
  width: 100%;
  min-width: 0;
  height: auto;
}
.grid-line {
  stroke: var(--stroke);
  stroke-dasharray: 3 3;
}
.axis-label, .x-label {
  fill: var(--muted);
  font-size: 11px;
  font-family: inherit;
}
.x-label.active {
  fill: var(--accent);
  font-weight: 700;
}
.trend-bar {
  fill: #bdccff;
  transition: fill .15s ease;
}
.bar-group:hover .trend-bar {
  fill: #5975ff;
}
.trend-bar.active {
  fill: var(--action);
}
.trend-bar.incomplete {
  fill: #ffd88a;
}
.trend-line {
  fill: none;
  stroke: #1a34e8;
  stroke-width: 2;
  opacity: 0.45;
  pointer-events: none;
}
.trend-dot {
  fill: var(--surface);
  stroke: var(--accent);
  stroke-width: 2;
}
.trend-dot.active {
  fill: var(--action);
  stroke: var(--surface);
}
.missing-dot {
  fill: var(--muted);
  font-size: 12px;
}
.bar-group {
  cursor: pointer;
  outline: none;
}
</style>
