<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import Button from 'primevue/button'
import SelectButton from 'primevue/selectbutton'
import geometry from './russia-regions.json'
import yandexLogo from './yandex-tiles-logo.png'
import { clusterByGrid, featureGeoSummary, spreadMarkers, unwrapFeature, unwrapLongitude } from './networkGeo'
import { indexTone, kinds, kindShortLabels } from './networkMetrics'
import { electricityAlertIndex, electricityDeviationLabel, electricityDeviationStatus } from '../analytics/electricityDeviations'
import { apiBlob, money, number } from '../../api'

const props = defineProps({
  level: { type: String, required: true },
  region: { type: String, default: '' },
  rows: { type: Array, default: () => [] },
  objectRows: { type: Array, default: () => [] },
  regionNames: { type: Object, default: () => ({}) },
  cityNames: { type: Object, default: () => ({}) },
  unit: { type: String, default: '' },
  selectedId: { type: String, default: '' },
  singleObject: { type: Boolean, default: false },
})
const emit = defineEmits(['select', 'viewport-change'])

const mapEl = ref(null)
const filterMode = ref('all')
const schemeMode = ref(false)
const autoFallback = ref(false)
const tilesNotConfigured = ref(false)
const compactHeight = computed(() => props.singleObject)

const filterOptions = [
  { value: 'all', label: 'Все' },
  { value: 'excess', label: 'Превышение > 20%' },
]
const modeOptions = [
  { value: false, label: 'Карта' },
  { value: true, label: 'Схема' },
]

const tonePalette = {
  efficient: { fill: '#43a884', stroke: '#1c6c54', soft: '#d9f2e6' },
  elevated: { fill: '#e0a93b', stroke: '#825907', soft: '#fff1cc' },
  excess: { fill: '#df564e', stroke: '#9b1c1c', soft: '#fde2e1' },
  missing: { fill: '#9aa8c2', stroke: '#5c6074', soft: '#e8edf7' },
}

const unwrappedFeatures = geometry.features.map(unwrapFeature)
const regionMeta = new Map()
for (const feature of unwrappedFeatures) {
  const reg = feature.properties?.region_id
  if (!reg) continue
  const summary = featureGeoSummary(feature)
  const existing = regionMeta.get(reg)
  if (!existing) {
    regionMeta.set(reg, summary)
  } else if (summary.bounds) {
    const prev = existing.bounds
    existing.bounds = prev
      ? [
          [Math.min(prev[0][0], summary.bounds[0][0]), Math.min(prev[0][1], summary.bounds[0][1])],
          [Math.max(prev[1][0], summary.bounds[1][0]), Math.max(prev[1][1], summary.bounds[1][1])],
        ]
      : summary.bounds
    if (!existing.anchor) existing.anchor = summary.anchor
  }
}

const rowsByRegion = computed(() => {
  const map = new Map()
  if (props.level === 'region') {
    for (const row of props.rows) map.set(row.region_id || row.id, row)
  }
  return map
})

const sourceObjects = computed(() => {
  if (props.singleObject) return props.rows
  return props.objectRows.length ? props.objectRows : props.rows
})

const filteredObjects = computed(() => {
  if (props.singleObject || filterMode.value === 'all') return sourceObjects.value
  return sourceObjects.value.filter(
    (row) => row.anomaly_count > 0,
  )
})

let map = null
let tileLayer = null
let regionsLayer = null
let markersLayer = null
let resizeObserver = null
let lastFitSignature = ''

function escapeHtml(text) {
  return String(text ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
}

function buildTooltipHtml(row) {
  const tone = indexTone(row.index)
  const palette = tonePalette[tone]
  const indexText = row.index == null ? electricityDeviationStatus(row.deviationStatus) : electricityDeviationLabel(row.index)
  const kindLabel = row.kind ? kinds[row.kind] || row.kind : `${row.object_count} объектов`
  const addrLine = row.address ? `<div class="net-tt-sub">${escapeHtml(row.address)}</div>` : ''
  const metricLine =
    row.quantity != null
      ? `${number(row.quantity)} ${escapeHtml(props.unit)}${row.cost_rub != null ? ` · ${escapeHtml(money(row.cost_rub))}` : ''}`
      : 'Нет расчёта по ресурсу'
  const excessLine =
    row.anomaly_count > 0
      ? `<div class="net-tt-alert">Превышений: ${row.anomaly_count}${row.excess_cost_rub ? ` · электричество ${escapeHtml(money(row.excess_cost_rub))}` : ''}</div>`
      : ''
  const hint = props.singleObject
    ? ''
    : `<div class="net-tt-hint">${row.branch_id ? 'Нажмите для разбора объекта' : 'Нажмите для перехода'}</div>`
  return `<div class="net-tt">
    <div class="net-tt-head">
      <strong>${escapeHtml(row.name)}</strong>
      <span class="net-tt-badge" style="background:${palette.soft};color:${palette.stroke}">${escapeHtml(indexText)}</span>
    </div>
    <div class="net-tt-sub">${escapeHtml(kindLabel)}</div>
    ${row.index != null ? '<div class="net-tt-sub">К ожидаемому расходу электричества</div>' : ''}
    ${addrLine}
    <div class="net-tt-metric">${metricLine}</div>
    ${excessLine}
    ${hint}
  </div>`
}

function clusterTitle(cluster) {
  const cities = new Set(cluster.items.map((item) => item.city_id).filter(Boolean))
  if (cities.size === 1) {
    const [cid] = cities
    return props.cityNames[cid] || 'Кластер города'
  }
  const regions = new Set(cluster.items.map((item) => item.region_id).filter(Boolean))
  if (regions.size === 1) {
    const [rid] = regions
    return props.regionNames[rid] || 'Кластер региона'
  }
  return 'Кластер объектов'
}

function buildClusterTooltipHtml(cluster) {
  const tone = indexTone(cluster.displayIndex)
  const palette = tonePalette[tone]
  const displayText = cluster.displayIndex == null ? 'Недостаточно данных' : electricityDeviationLabel(cluster.displayIndex)
  const avgText = cluster.weightedIndex == null ? '—' : electricityDeviationLabel(cluster.weightedIndex)
  const maxText = cluster.maxIndex == null ? '—' : electricityDeviationLabel(cluster.maxIndex)
  const peakHighlight =
    cluster.maxIndex != null &&
    cluster.maxIndex > electricityAlertIndex &&
    cluster.weightedIndex != null &&
    Math.abs(cluster.maxIndex - cluster.weightedIndex) >= 1
  const metricLine =
    cluster.quantity != null
      ? `${number(cluster.quantity)} ${escapeHtml(props.unit)}${cluster.costRub != null ? ` · ${escapeHtml(money(cluster.costRub))}` : ''}`
      : 'Нет расчёта по ресурсу'
  const excessLine =
    cluster.anomalyCount > 0
      ? `<div class="net-tt-alert">С превышением &gt; 20%: ${cluster.anomalyCount} из ${cluster.count}${cluster.excessCostRub ? ` · электричество ${escapeHtml(money(cluster.excessCostRub))}` : ''}</div>`
      : ''
  return `<div class="net-tt">
    <div class="net-tt-head">
      <strong>${escapeHtml(clusterTitle(cluster))} · ${cluster.count} об.</strong>
      <span class="net-tt-badge" style="background:${palette.soft};color:${palette.stroke}">${escapeHtml(displayText)}</span>
    </div>
    <div class="net-tt-sub">Электричество к ожидаемому · суммарно ${escapeHtml(avgText)} · максимум ${escapeHtml(maxText)}${peakHighlight ? ' (показан пик)' : ''}</div>
    <div class="net-tt-metric">${metricLine}</div>
    ${excessLine}
    <div class="net-tt-hint">Нажмите, чтобы приблизить кластер</div>
  </div>`
}

function createTileLayer() {
  const requests = new WeakMap()
  const YandexLayer = L.GridLayer.extend({
    createTile({ z, x, y }, done) {
      const tile = document.createElement('img')
      tile.alt = ''
      const request = new AbortController()
      requests.set(tile, request)
      apiBlob(`/analytics/network/tiles/${z}/${x}/${y}`, { signal: request.signal })
        .then(async (blob) => {
          if (request.signal.aborted) return
          const url = URL.createObjectURL(blob)
          try {
            tile.src = url
            await tile.decode()
          } finally {
            URL.revokeObjectURL(url)
          }
        })
        .then(() => {
          if (!request.signal.aborted) done(null, tile)
        }, (error) => {
          if (!request.signal.aborted) done(error, tile)
        })
        .finally(() => requests.delete(tile))
      return tile
    },
  })
  const layer = new YandexLayer({ attribution: '© Яндекс Карты' })
  let tileLoaded = false
  let tileFailed = false
  layer.on('loading', () => {
    tileLoaded = false
    tileFailed = false
  })
  layer.on('tileload', () => {
    tileLoaded = true
  })
  layer.on('tileerror', ({ error }) => {
    tileFailed = true
    if (error?.status === 503 && error.message === 'Подложка карты не настроена') {
      tilesNotConfigured.value = true
    }
  })
  layer.on('load', () => {
    if (!tileLoaded && tileFailed && !schemeMode.value) {
      autoFallback.value = !tilesNotConfigured.value
      schemeMode.value = true
    }
  })
  layer.on('tileunload', ({ tile }) => {
    requests.get(tile)?.abort()
  })
  return layer
}

function syncTileLayer() {
  if (!map || !tileLayer) return
  if (schemeMode.value) {
    if (map.hasLayer(tileLayer)) map.removeLayer(tileLayer)
  } else if (!map.hasLayer(tileLayer)) {
    tileLayer.addTo(map)
  }
}

function regionStyle(feature) {
  const regId = feature.properties?.region_id || ''
  const row = rowsByRegion.value.get(regId)
  const isCurrentRegion = props.region && regId === props.region
  const tone = row ? indexTone(row.index) : 'missing'
  const palette = tonePalette[tone]

  if (props.level === 'region') {
    const visible = Boolean(row) && (!props.singleObject && (filterMode.value === 'all' || row.anomaly_count > 0))
    if (!visible) {
      return {
        color: schemeMode.value ? '#d3dcef' : '#cfd9eb',
        weight: 0.9,
        fillColor: '#eef2fb',
        fillOpacity: schemeMode.value ? 0.9 : 0.22,
      }
    }
    return {
      color: row.anomaly_count ? '#a62c24' : '#ffffff',
      weight: row.anomaly_count ? 1.8 : 1.1,
      fillColor: palette.fill,
      fillOpacity: schemeMode.value ? 0.85 : 0.45,
    }
  }

  if (isCurrentRegion) {
    return {
      color: '#1a34e8',
      weight: 2,
      dashArray: props.level === 'object' ? '5 4' : undefined,
      fillColor: '#dfe7ff',
      fillOpacity: schemeMode.value ? 0.45 : 0.08,
    }
  }
  return {
    color: schemeMode.value ? '#d5deef' : '#dde4f2',
    weight: 0.8,
    fillColor: '#f5f7fd',
    fillOpacity: schemeMode.value ? 0.78 : 0.06,
  }
}

function renderRegions() {
  if (!regionsLayer) return
  regionsLayer.clearLayers()
  const geo = L.geoJSON(
    { type: 'FeatureCollection', features: unwrappedFeatures },
    {
      style: regionStyle,
      onEachFeature(feature, layer) {
        if (props.level !== 'region') return
        const regId = feature.properties?.region_id || ''
        const row = rowsByRegion.value.get(regId)
        if (!row) return
        layer.on({
          mouseover() {
            layer.setStyle({ weight: 2.6, color: '#1937ff', fillOpacity: schemeMode.value ? 0.95 : 0.65 })
            if (!L.Browser.ie && !L.Browser.opera && !L.Browser.edge) layer.bringToFront()
          },
          mouseout() {
            geo.resetStyle(layer)
          },
          click() {
            emit('select', row)
          },
        })
        layer.bindTooltip(buildTooltipHtml(row), {
          sticky: true,
          direction: 'top',
          offset: [0, -6],
          className: 'net-map-tooltip',
        })
      },
    },
  )
  regionsLayer.addLayer(geo)
}

function makeMarkerIcon(row, displayLabel) {
  const tone = indexTone(row.index)
  const palette = tonePalette[tone]
  const active = props.selectedId && row.id === props.selectedId
  const hasExcess = row.anomaly_count > 0
  const idx = row.index == null ? '—' : electricityDeviationLabel(Math.round(Number(row.index)))
  const badge = row.kind ? kindShortLabels[row.kind] || '' : ''
  return L.divIcon({
    className: 'net-pin-wrap',
    iconSize: [0, 0],
    html: `<button type="button" class="net-point-pin tone-${tone} ${hasExcess ? 'has-excess' : ''} ${active ? 'is-selected' : ''}" aria-label="${escapeHtml(row.name)}">
      <span class="net-point-circle" style="--pin-bg:${palette.fill};--pin-bd:${palette.stroke}">
        <span class="net-point-score">${escapeHtml(idx)}</span>
      </span>
      ${displayLabel ? `<span class="net-point-tag">${badge ? `<em>${escapeHtml(badge)}</em> ` : ''}${escapeHtml(displayLabel)}</span>` : ''}
    </button>`,
  })
}

function makeClusterIcon(cluster) {
  const tone = indexTone(cluster.displayIndex)
  const palette = tonePalette[tone]
  const hasExcess = cluster.anomalyCount > 0
  const idx = cluster.displayIndex == null ? '—' : electricityDeviationLabel(Math.round(Number(cluster.displayIndex)))
  return L.divIcon({
    className: 'net-pin-wrap',
    iconSize: [0, 0],
    html: `<button type="button" class="net-cluster-pin tone-${tone} ${hasExcess ? 'has-excess' : ''}" aria-label="${escapeHtml(clusterTitle(cluster))}: ${cluster.count} объектов">
      <span class="net-cluster-dot" style="--pin-bg:${palette.fill};--pin-bd:${palette.stroke}">
        <span>${escapeHtml(idx)}</span>
        <em class="net-cluster-count">${cluster.count}</em>
      </span>
    </button>`,
  })
}

function cellSizeForZoom(zoom) {
  if (props.singleObject) return 0
  if (zoom >= 11) return 0
  if (zoom === 10) return 30
  if (zoom >= 8) return 44
  if (zoom >= 6) return 54
  return 66
}

function inCurrentBounds(item, bounds) {
  if (!bounds || item.latitude == null || item.longitude == null) return false
  return bounds.contains([Number(item.latitude), unwrapLongitude(Number(item.longitude))])
}

function emitViewportChange() {
  if (!map || props.singleObject) return
  const bounds = map.getBounds()
  const visibleIds = []
  for (const item of filteredObjects.value) {
    if (inCurrentBounds(item, bounds)) visibleIds.push(item.id || item.branch_id)
  }
  emit('viewport-change', {
    visibleIds,
    visibleCount: visibleIds.length,
    totalCount: filteredObjects.value.length,
    zoom: map.getZoom(),
  })
}

function renderMarkers() {
  if (!markersLayer || !map) return
  markersLayer.clearLayers()
  if (props.singleObject) {
    const points = spreadMarkers(props.rows, 0.003, 0.0052)
    for (const { row, lat, lon } of points) {
      const shortName = row.name.replace('Сортировочный центр ', 'СЦ ').replace('Логистический центр ', 'ЛЦ ')
      const marker = L.marker([lat, unwrapLongitude(lon)], {
        icon: makeMarkerIcon(row, shortName),
        keyboard: true,
        riseOnHover: true,
      })
      marker.bindTooltip(buildTooltipHtml(row), {
        direction: 'top',
        offset: [0, -14],
        className: 'net-map-tooltip',
      })
      markersLayer.addLayer(marker)
    }
    return
  }

  const zoom = map.getZoom()
  const cellPx = cellSizeForZoom(zoom)
  const items = clusterByGrid(
    filteredObjects.value,
    (lat, lon) => map.latLngToContainerPoint([lat, unwrapLongitude(lon)]),
    cellPx,
  )
  const bounds = map.getBounds()
  const singleInView = items.filter((item) => !item.isCluster && inCurrentBounds(item.row, bounds))
  const showLabels = zoom >= 9 && singleInView.length <= 8

  const tooltipPlacement = (lat, lon, gap = 14) => {
    const pt = map.latLngToContainerPoint([lat, unwrapLongitude(lon)])
    const placeBelow = pt.y < 210
    return {
      direction: placeBelow ? 'bottom' : 'top',
      offset: [0, placeBelow ? gap : -gap],
      className: 'net-map-tooltip',
    }
  }

  for (const entry of items) {
    if (entry.isCluster) {
      const marker = L.marker([entry.lat, unwrapLongitude(entry.lon)], {
        icon: makeClusterIcon(entry),
        keyboard: true,
        riseOnHover: true,
      })
      marker.bindTooltip(buildClusterTooltipHtml(entry), tooltipPlacement(entry.lat, entry.lon, 16))
      marker.on('click', (event) => {
        L.DomEvent.stopPropagation(event)
        const [[south, west], [north, east]] = entry.bounds
        const span = Math.max(north - south, east - west)
        if (span > 0.01 && map.getZoom() < 10) {
          map.fitBounds([[south, unwrapLongitude(west)], [north, unwrapLongitude(east)]], {
            padding: [48, 48],
            maxZoom: 12,
          })
        } else {
          map.setView([entry.lat, unwrapLongitude(entry.lon)], Math.max(map.getZoom() + 2, 12))
        }
      })
      markersLayer.addLayer(marker)
    } else {
      const { row, lat, lon } = entry
      const shortName = row.name.replace('Сортировочный центр ', 'СЦ ').replace('Логистический центр ', 'ЛЦ ')
      const showTag = showLabels && inCurrentBounds(row, bounds)
      const marker = L.marker([lat, unwrapLongitude(lon)], {
        icon: makeMarkerIcon(row, showTag ? shortName : ''),
        keyboard: true,
        riseOnHover: true,
      })
      marker.bindTooltip(buildTooltipHtml(row), tooltipPlacement(lat, lon, 14))
      marker.on('click', (event) => {
        L.DomEvent.stopPropagation(event)
        emit('select', row)
      })
      markersLayer.addLayer(marker)
    }
  }
}

function fitView(force = false) {
  if (!map) return
  const signature = `${props.level}:${props.region}:${props.singleObject}:${filterMode.value}:${filteredObjects.value.map((r) => r.id).join(',')}`
  if (!force && signature === lastFitSignature) return
  lastFitSignature = signature

  const coords = filteredObjects.value
    .filter((item) => item.latitude != null && item.longitude != null)
    .map((item) => [Number(item.latitude), unwrapLongitude(Number(item.longitude))])

  if (props.singleObject && coords.length) {
    map.setView(coords[0], 13, { animate: false })
    return
  }
  if (coords.length >= 2) {
    const bounds = L.latLngBounds(coords)
    map.fitBounds(bounds, {
      padding: [36, 36],
      maxZoom: props.level === 'region' ? 5 : props.level === 'city' ? 10 : 14,
      animate: false,
    })
    return
  }
  if (coords.length === 1) {
    map.setView(coords[0], props.level === 'region' ? 5 : props.level === 'city' ? 9 : 13, { animate: false })
    return
  }
  const fallback = props.region ? regionMeta.get(props.region)?.bounds : null
  if (fallback) {
    map.fitBounds(fallback, { padding: [24, 24], maxZoom: 7, animate: false })
  } else {
    map.fitBounds([[42, 24], [69, 140]], { padding: [20, 20], animate: false })
  }
}

function switchScheme(nextScheme) {
  schemeMode.value = nextScheme
  autoFallback.value = false
}

onMounted(() => {
  if (!mapEl.value) return
  map = L.map(mapEl.value, {
    zoomControl: false,
    attributionControl: true,
    minZoom: 2,
    maxZoom: 17,
    preferCanvas: true,
  })
  map.attributionControl.setPrefix('<a href="https://leafletjs.com" title="Библиотека интерактивных карт" target="_blank" rel="noopener noreferrer">Leaflet</a>')
  tileLayer = createTileLayer()
  regionsLayer = L.layerGroup().addTo(map)
  markersLayer = L.layerGroup().addTo(map)
  syncTileLayer()
  renderRegions()
  fitView(true)
  renderMarkers()
  emitViewportChange()

  map.on('moveend', () => {
    renderMarkers()
    emitViewportChange()
  })

  resizeObserver = new ResizeObserver(() => {
    map?.invalidateSize({ animate: false })
  })
  resizeObserver.observe(mapEl.value)
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  resizeObserver = null
  map?.remove()
  map = null
})

watch(
  [() => props.level, () => props.region, () => props.rows, () => props.objectRows, () => props.unit, () => props.selectedId, filterMode],
  () => {
    renderRegions()
    fitView(false)
    renderMarkers()
    emitViewportChange()
  },
  { deep: false },
)

watch(schemeMode, () => {
  syncTileLayer()
  renderRegions()
})

defineExpose({ resetView: () => fitView(true) })
</script>

<template>
  <div class="network-map">
    <div class="map-toolbar">
      <div v-if="!singleObject" class="map-toolbar-group">
        <SelectButton
          v-model="filterMode"
          :options="filterOptions"
          optionLabel="label"
          optionValue="value"
          :allowEmpty="false"
          size="small"
          aria-label="Фильтр меток карты"
        />
      </div>
      <div class="map-toolbar-group">
        <SelectButton
          v-if="!tilesNotConfigured"
          :modelValue="schemeMode"
          @update:modelValue="switchScheme"
          :options="modeOptions"
          optionLabel="label"
          optionValue="value"
          :allowEmpty="false"
          size="small"
          aria-label="Режим подложки карты"
        />
        <small v-else class="muted" role="status">Схема объектов</small>
        <small v-if="autoFallback" class="muted" role="status">Подложка временно недоступна. Нажмите «Карта», чтобы повторить.</small>
      </div>
    </div>

    <div class="network-map-frame" :class="{ 'is-compact': compactHeight, 'is-scheme': schemeMode }">
      <div ref="mapEl" class="network-map-canvas" aria-label="Интерактивная карта объектов Почты России" />
      <a v-if="!schemeMode" class="map-provider-logo" href="https://yandex.ru/maps/" target="_blank" rel="noopener noreferrer">
        <img :src="yandexLogo" width="132" height="72" alt="Яндекс Карты" />
      </a>
      <div class="map-zoom-controls" aria-label="Управление масштабом карты">
        <Button type="button" label="+" size="small" severity="secondary" outlined aria-label="Приблизить" @click="map?.zoomIn()" />
        <Button type="button" label="−" size="small" severity="secondary" outlined aria-label="Отдалить" @click="map?.zoomOut()" />
        <Button
          v-if="!singleObject"
          type="button"
          label="Сбросить вид"
          size="small"
          severity="secondary"
          outlined
          @click="fitView(true)"
        />
      </div>
    </div>

    <p v-if="!singleObject && filterMode === 'excess' && !filteredObjects.length" class="muted map-empty-filter">
      В этом срезе нет точек с превышением более 20%.
    </p>

    <ul class="network-map-legend" aria-label="Отклонение от ожидаемого расхода электричества">
      <li><i class="dot-efficient" />На уровне ожидаемого или ниже</li>
      <li><i class="dot-elevated" />До +20%</li>
      <li><i class="dot-excess" />Более +20%</li>
      <li><i class="dot-missing" />Недостаточно данных</li>
      <li><i class="dot-excess-ring" />Есть объекты с превышением</li>
    </ul>
  </div>
</template>

<style scoped>
.network-map {
  display: grid;
  gap: 10px;
}
.map-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
}
.map-toolbar-group {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.network-map-frame {
  position: relative;
  isolation: isolate;
  z-index: 1;
  height: 440px;
  border: 1px solid var(--stroke);
  border-radius: 14px;
  overflow: hidden;
  background: #edf2fb;
}
.network-map-frame.is-compact {
  height: 275px;
}
.network-map-frame.is-scheme .network-map-canvas {
  background: radial-gradient(circle at 20% 20%, #f8faff 0%, #eaf0fb 100%);
}
.network-map-canvas {
  width: 100%;
  height: 100%;
}
.map-zoom-controls {
  position: absolute;
  right: 12px;
  top: 12px;
  z-index: 650;
  display: flex;
  gap: 4px;
  padding: 4px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.94);
  border: 1px solid var(--stroke);
  box-shadow: var(--shadow-sm);
}
.map-zoom-controls :deep(.p-button) {
  min-width: 30px;
  min-height: 30px;
  padding: 4px 8px;
  margin: 0;
}
.map-provider-logo {
  position: absolute;
  left: 0;
  bottom: 0;
  z-index: 650;
  line-height: 0;
}
.map-empty-filter {
  margin: 0;
  font-size: 13px;
}
.network-map-legend {
  display: flex;
  gap: 8px 16px;
  flex-wrap: wrap;
  margin: 0;
  padding: 0;
  list-style: none;
  font-size: 12px;
  color: var(--muted);
}
.network-map-legend li {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.network-map-legend i {
  display: inline-block;
  width: 11px;
  height: 11px;
  border-radius: 50%;
}
.dot-efficient { background: #43a884; }
.dot-elevated { background: #e0a93b; }
.dot-excess { background: #df564e; }
.dot-missing { background: #9aa8c2; }
.dot-excess-ring { border: 2px solid #9b1c1c; background: transparent; }

.network-map :deep(.leaflet-tile-pane) {
  filter: saturate(0.68) brightness(1.03) contrast(0.96);
  opacity: 0.92;
}
.network-map :deep(.leaflet-control-attribution) {
  font-size: 10px;
  background: rgba(255, 255, 255, 0.78);
}
.network-map :deep(.net-pin-wrap) {
  background: none;
  border: 0;
}
.network-map :deep(.net-region-pin),
.network-map :deep(.net-point-pin),
.network-map :deep(.net-cluster-pin) {
  display: inline-flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  transform: translate(-50%, -50%);
  padding: 0;
  border: 0;
  background: transparent;
  cursor: pointer;
  font: inherit;
}
.network-map :deep(.net-pin-dot),
.network-map :deep(.net-point-circle),
.network-map :deep(.net-cluster-dot) {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 28px;
  height: 28px;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--pin-bg);
  border: 2px solid #fff;
  color: #fff;
  font-size: 11.5px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  box-shadow: 0 2px 8px rgba(17, 29, 92, 0.24);
  transition: transform .15s ease;
}
.network-map :deep(.net-cluster-dot) {
  min-width: 34px;
  height: 34px;
  padding: 0 8px;
  font-size: 12.5px;
}
.network-map :deep(.net-cluster-count) {
  position: absolute;
  top: -6px;
  right: -7px;
  min-width: 17px;
  height: 17px;
  padding: 0 4px;
  border-radius: 999px;
  background: #111d5c;
  border: 1.5px solid #fff;
  color: #fff;
  font-style: normal;
  font-size: 10px;
  font-weight: 700;
  line-height: 14px;
  text-align: center;
}
.network-map :deep(.net-region-pin:hover .net-pin-dot),
.network-map :deep(.net-point-pin:hover .net-point-circle),
.network-map :deep(.net-cluster-pin:hover .net-cluster-dot) {
  transform: scale(1.12);
}
.network-map :deep(.has-excess .net-pin-dot),
.network-map :deep(.has-excess .net-point-circle),
.network-map :deep(.has-excess .net-cluster-dot) {
  box-shadow: 0 0 0 2.5px #a62c24, 0 3px 9px rgba(166, 44, 36, 0.35);
}
.network-map :deep(.is-selected .net-point-circle) {
  box-shadow: 0 0 0 3px var(--action), 0 4px 12px rgba(25, 55, 255, 0.4);
}
.network-map :deep(.net-pin-caption),
.network-map :deep(.net-point-tag) {
  padding: 1px 6px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.94);
  border: 1px solid var(--stroke);
  color: var(--ink);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.3;
  white-space: nowrap;
  box-shadow: 0 1px 4px rgba(18, 28, 66, 0.1);
}
.network-map :deep(.net-point-tag em) {
  font-style: normal;
  color: var(--accent);
}
.network-map :deep(.net-map-tooltip) {
  padding: 0;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  box-shadow: var(--shadow-md);
  background: var(--surface);
  color: var(--ink);
  white-space: normal;
}
.network-map :deep(.net-tt) {
  min-width: 210px;
  max-width: 280px;
  padding: 10px 12px;
  font: 12.5px/1.4 'Golos Text', Arial, sans-serif;
  white-space: normal;
  overflow-wrap: break-word;
}
.network-map :deep(.net-tt-head) {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.network-map :deep(.net-tt-head strong) {
  font-size: 13px;
  white-space: normal;
}
.network-map :deep(.net-tt-badge) {
  flex: 0 0 auto;
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.network-map :deep(.net-tt-sub) {
  margin-top: 2px;
  color: var(--muted);
  font-size: 11.5px;
}
.network-map :deep(.net-tt-metric) {
  margin-top: 6px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.network-map :deep(.net-tt-alert) {
  margin-top: 4px;
  color: var(--danger-ink);
  font-weight: 600;
}
.network-map :deep(.net-tt-hint) {
  margin-top: 6px;
  padding-top: 5px;
  border-top: 1px solid var(--stroke);
  color: var(--accent);
  font-size: 11px;
  font-weight: 600;
}
@media (max-width: 650px) {
  .network-map-frame {
    height: 360px;
  }
}
</style>
