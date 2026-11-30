<script setup>
import { computed } from 'vue'
import { geoConicConformal, geoPath } from 'd3-geo'
import geometry from './russia-regions.json'
import { indexTone } from './networkMetrics'
import { number } from '../../api'

const props = defineProps({ level: String, region: String, rows: Array })
const emit = defineEmits(['select'])
const width = 960
const height = 500
const projection = geoConicConformal().parallels([50, 70]).rotate([-100, 0]).center([0, 60])
  .fitExtent([[25, 20], [width - 25, height - 20]], geometry)
const path = geoPath(projection).digits(2)
const shapes = geometry.features.map((feature) => ({
  id: feature.properties.id,
  region: feature.properties.region_id,
  path: path(feature),
  bounds: path.bounds(feature),
}))
const rowsByID = computed(() => new Map(props.rows.map((row) => [row.id, row])))
const national = computed(() => props.level === 'region')
const regionShape = computed(() => shapes.find((shape) => shape.region === props.region))
const projected = computed(() => national.value ? [] : props.rows
  .filter((row) => row.latitude != null && row.longitude != null)
  .map((row) => ({ row, point: projection([row.longitude, row.latitude]) })))

const viewport = computed(() => {
  if (national.value) return { scale: 1, x: 0, y: 0 }
  const centerPoints = projected.value.map(({ point }) => point)
  const bounds = props.level === 'object' && centerPoints.length ? centerPoints : regionShape.value?.bounds || centerPoints
  if (!bounds.length) return { scale: 1, x: 0, y: 0 }
  const xMin = Math.min(...bounds.map(([x]) => x))
  const xMax = Math.max(...bounds.map(([x]) => x))
  const yMin = Math.min(...bounds.map(([, y]) => y))
  const yMax = Math.max(...bounds.map(([, y]) => y))
  const scale = Math.min((width - 152) / Math.max(xMax - xMin, 0.25), (height - 120) / Math.max(yMax - yMin, 0.25))
  return { scale, x: width / 2 - (xMin + xMax) * scale / 2, y: height / 2 - (yMin + yMax) * scale / 2 }
})
const markers = computed(() => projected.value.map(({ row, point }) => ({
  row,
  x: point[0] * viewport.value.scale + viewport.value.x,
  y: point[1] * viewport.value.scale + viewport.value.y,
})))

function label(row) {
  const index = row.index == null ? 'недостаточно данных' : `индекс ${number(row.index)}`
  return `${row.name}. ${index}. Превышений ${row.anomaly_count}.`
}
</script>

<template>
  <div class="network-map">
    <svg :viewBox="`0 0 ${width} ${height}`" role="group" aria-label="Карта объектов Почты России">
      <title>Карта объектов Почты России</title>
      <g v-if="national">
        <path
          v-for="shape in shapes"
          :key="shape.id"
          :d="shape.path"
          class="network-map-region"
          :class="[indexTone(rowsByID.get(shape.region)?.index), { 'is-selectable': rowsByID.has(shape.region), 'has-excess': rowsByID.get(shape.region)?.anomaly_count }]"
          :role="rowsByID.has(shape.region) ? 'button' : undefined"
          :tabindex="rowsByID.has(shape.region) ? 0 : undefined"
          :aria-label="rowsByID.has(shape.region) ? label(rowsByID.get(shape.region)) : undefined"
          @click="rowsByID.has(shape.region) && emit('select', rowsByID.get(shape.region))"
          @keydown.enter.prevent="rowsByID.has(shape.region) && emit('select', rowsByID.get(shape.region))"
          @keydown.space.prevent="rowsByID.has(shape.region) && emit('select', rowsByID.get(shape.region))"
        >
          <title v-if="rowsByID.has(shape.region)">{{ label(rowsByID.get(shape.region)) }}</title>
        </path>
      </g>
      <path
        v-else-if="regionShape"
        :d="regionShape.path"
        class="network-map-region missing"
        :transform="`translate(${viewport.x} ${viewport.y}) scale(${viewport.scale})`"
        aria-hidden="true"
      />
      <g
        v-for="{ row, x, y } in markers"
        :key="row.id"
        :transform="`translate(${x} ${y})`"
        class="network-map-marker"
        role="button"
        tabindex="0"
        :aria-label="label(row)"
        @click="emit('select', row)"
        @keydown.enter.prevent="emit('select', row)"
        @keydown.space.prevent="emit('select', row)"
      >
        <title>{{ label(row) }}</title>
        <circle r="17" fill="transparent" />
        <circle v-if="row.anomaly_count" r="13" class="excess-ring" />
        <circle r="8" :class="indexTone(row.index)" class="marker-dot" />
        <text v-if="level === 'city'" x="14" y="-11" class="network-map-label">{{ row.name }}</text>
      </g>
    </svg>
    <ul class="network-map-legend" aria-label="Цвета индекса и сигналы">
      <li><i class="efficient"></i>До 100</li>
      <li><i class="elevated"></i>Свыше 100 до 120</li>
      <li><i class="excess"></i>Свыше 120</li>
      <li><i class="missing"></i>Недостаточно данных</li>
      <li><i class="excess-outline"></i>Есть превышения</li>
    </ul>
  </div>
</template>

<style scoped>
.network-map { --efficient: #79c4a7; --elevated: #edc879; --excess: #e47e75; --missing: #dbe4ef; }
.network-map svg { display: block; width: 100%; height: auto; background: #f1f6fd; border-radius: 14px; }
.network-map-region { stroke: #fff; stroke-width: 0.8; vector-effect: non-scaling-stroke; }
.network-map-region.has-excess { stroke: #a62c24; stroke-width: 2; }
.network-map-region.is-selectable, .network-map-marker { cursor: pointer; }
.network-map-region.is-selectable:is(:hover, :focus-visible) { stroke: #17354d; stroke-width: 2.5; }
.network-map-marker:is(:hover, :focus-visible) .marker-dot { stroke: #17354d; stroke-width: 4; }
.marker-dot { stroke: #fff; stroke-width: 2; }
.excess-ring { fill: none; stroke: #a62c24; stroke-width: 2; }
.network-map-label { fill: #14334d; font-size: 16px; font-weight: 600; paint-order: stroke; stroke: #f1f6fd; stroke-width: 4; stroke-linejoin: round; }
.efficient { fill: var(--efficient); background: var(--efficient); }
.elevated { fill: var(--elevated); background: var(--elevated); }
.excess { fill: var(--excess); background: var(--excess); }
.missing { fill: var(--missing); background: var(--missing); }
.network-map-legend { display: flex; gap: 8px 16px; flex-wrap: wrap; margin: 12px 0 0; padding: 0; list-style: none; font-size: 12px; color: var(--muted); }
.network-map-legend li { display: inline-flex; align-items: center; gap: 6px; }
.network-map-legend i { width: 11px; height: 11px; border-radius: 50%; }
.excess-outline { border: 2px solid #a62c24; }
</style>
