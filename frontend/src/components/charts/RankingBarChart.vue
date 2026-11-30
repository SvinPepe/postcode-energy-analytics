<script setup>
import { computed } from 'vue'
import { money, number } from '../../api'

const props = defineProps({
  items: { type: Array, required: true },
  valueKind: { type: String, default: 'money' },
  unit: { type: String, default: '' },
  activeId: { type: String, default: '' },
  title: { type: String, default: '' },
  subtitle: { type: String, default: '' },
})

const emit = defineEmits(['select'])

const sorted = computed(() =>
  [...props.items]
    .filter((item) => item.value !== null && item.value !== undefined && !Number.isNaN(Number(item.value)))
    .sort((a, b) => Number(b.value) - Number(a.value))
    .slice(0, 10),
)

const maxVal = computed(() => {
  const vals = sorted.value.map((i) => Math.max(0, Number(i.value)))
  return Math.max(...vals, 1)
})

function formatValue(val) {
  return props.valueKind === 'money'
    ? money(val)
    : `${number(val)}${props.unit ? ' ' + props.unit : ''}`
}

function widthPct(val) {
  const numeric = Math.max(0, Number(val))
  if (!numeric) return 0
  return Math.max(3, Math.round((numeric / maxVal.value) * 1000) / 10)
}
</script>

<template>
  <div class="chart-card" v-if="sorted.length">
    <div v-if="title || subtitle" class="chart-head">
      <div>
        <h3 v-if="title">{{ title }}</h3>
        <small v-if="subtitle">{{ subtitle }}</small>
      </div>
      <slot name="controls" />
    </div>
    <div class="hbar-list" role="list" :aria-label="title || 'Сравнение отделений'">
      <button
        v-for="(item, index) in sorted"
        :key="item.id"
        type="button"
        role="listitem"
        class="hbar-row"
        :class="{ active: activeId === item.id, top: index === 0 }"
        @click="emit('select', item)"
      >
        <div class="hbar-meta">
          <span class="hbar-rank">{{ index + 1 }}</span>
          <span class="hbar-label">{{ item.label }}</span>
          <span v-if="item.hint" class="hbar-hint">{{ item.hint }}</span>
        </div>
        <div class="hbar-track-wrap">
          <svg class="hbar-svg" viewBox="0 0 100 10" preserveAspectRatio="none" aria-hidden="true">
            <rect x="0" y="0" width="100" height="10" rx="5" class="hbar-bg" />
            <rect
              x="0"
              y="0"
              :width="widthPct(item.value)"
              height="10"
              rx="5"
              class="hbar-fill"
              :class="{ warn: item.tone === 'warning', danger: item.tone === 'danger' }"
            />
          </svg>
        </div>
        <strong class="hbar-val">{{ formatValue(item.value) }}</strong>
      </button>
    </div>
  </div>
</template>

<style scoped>
.chart-card {
  display: grid;
  gap: 14px;
}
.chart-head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: flex-start;
  gap: 10px 16px;
}
.chart-head h3 {
  margin: 0 0 2px;
}
.hbar-list {
  display: grid;
  gap: 8px;
}
.hbar-row {
  display: grid;
  grid-template-columns: minmax(160px, 1.35fr) minmax(120px, 2fr) auto;
  align-items: center;
  gap: 10px 14px;
  width: 100%;
  padding: 9px 12px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface);
  color: var(--ink);
  cursor: pointer;
  text-align: start;
  transition: border-color .15s ease, background .15s ease, transform .12s ease;
}
.hbar-row:hover {
  border-color: #93a9ff;
  background: var(--surface-tint);
}
.hbar-row.active {
  border-color: var(--action);
  background: var(--blue-soft);
}
.hbar-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.hbar-rank {
  display: inline-grid;
  place-items: center;
  flex: 0 0 22px;
  height: 22px;
  border-radius: 999px;
  background: var(--surface-soft);
  color: var(--muted);
  font-size: 11px;
  font-weight: 700;
}
.hbar-row.top .hbar-rank {
  background: var(--blue-selected);
  color: var(--accent);
}
.hbar-label {
  font-size: 13.5px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.hbar-hint {
  flex: 0 0 auto;
  font-size: 11.5px;
  color: var(--muted);
}
.hbar-track-wrap {
  min-width: 0;
}
.hbar-svg {
  display: block;
  width: 100%;
  height: 10px;
}
.hbar-bg {
  fill: var(--surface-soft);
}
.hbar-fill {
  fill: var(--action);
  transition: width .25s ease;
}
.hbar-fill.warn {
  fill: #e08200;
}
.hbar-fill.danger {
  fill: #c9304d;
}
.hbar-val {
  font-size: 13.5px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  color: var(--ink);
}
@media (max-width: 700px) {
  .hbar-row {
    grid-template-columns: 1fr auto;
    gap: 6px 10px;
  }
  .hbar-track-wrap {
    grid-column: 1 / -1;
    order: 3;
  }
  .hbar-hint {
    display: none;
  }
}
</style>
