import assert from 'node:assert/strict'
import { test } from 'node:test'
import { clusterByGrid, featureGeoSummary, spreadMarkers, unwrapFeature, unwrapLongitude } from './networkGeo.js'

test('unwrapLongitude keeps Chukotka continuous on eastern edge', () => {
  assert.equal(unwrapLongitude(37.6176), 37.6176)
  assert.equal(unwrapLongitude(-172.5), 187.5)
  const wrapped = {
    type: 'Feature',
    properties: { id: 'RUS-2321' },
    geometry: {
      type: 'MultiPolygon',
      coordinates: [[[[179.5, 66.0], [-179.5, 66.2], [-179.5, 65.8], [179.5, 66.0]]]],
    },
  }
  const summary = featureGeoSummary(unwrapFeature(wrapped))
  assert.ok(summary.bounds[0][1] >= 179.5 && summary.bounds[1][1] <= 180.5)
  assert.ok(summary.anchor[1] >= 179.5 && summary.anchor[1] <= 180.5)
})

test('spreadMarkers separates coincident coordinates without moving isolated pins', () => {
  const pins = spreadMarkers([
    { id: 'far', latitude: 55.75, longitude: 37.61 },
    { id: 'c1', latitude: 56.85, longitude: 60.59 },
    { id: 'c2', latitude: 56.8505, longitude: 60.5905 },
    { id: 'c3', latitude: 56.851, longitude: 60.591 },
  ])
  const far = pins.find((p) => p.row.id === 'far')
  assert.equal(far.shifted, false)
  assert.equal(far.lat, 55.75)

  const clustered = pins.filter((p) => p.row.id !== 'far')
  assert.equal(clustered.length, 3)
  assert.ok(clustered.every((p) => p.shifted))
  const distinctPairs = new Set(clustered.map((p) => `${p.lat.toFixed(5)}:${p.lon.toFixed(5)}`))
  assert.equal(distinctPairs.size, 3)
})

test('clusterByGrid elevates cluster displayIndex to maxIndex when any anomaly > 120', () => {
  const project = (lat, lon) => ({ x: lon * 10, y: lat * 10 })
  const items = [
    { id: 'o1', latitude: 56.8, longitude: 60.5, actual_kwh: 100, expected_kwh: 100, index: 100, anomaly_count: 0, excess_cost_rub: 0 },
    { id: 'o2', latitude: 56.9, longitude: 60.6, actual_kwh: 90, expected_kwh: 100, index: 90, anomaly_count: 0, excess_cost_rub: 0 },
    { id: 'o3', latitude: 57.0, longitude: 60.7, actual_kwh: 155, expected_kwh: 100, index: 155, anomaly_count: 1, excess_cost_rub: 4200 },
    { id: 'far', latitude: 45.0, longitude: 39.0, actual_kwh: 85, expected_kwh: 100, index: 85, anomaly_count: 0, excess_cost_rub: 0 },
  ]
  const clusters = clusterByGrid(items, project, 50)
  assert.equal(clusters.length, 2)

  const multi = clusters.find((c) => c.isCluster)
  assert.equal(multi.count, 3)
  assert.equal(multi.anomalyCount, 1)
  assert.equal(multi.maxIndex, 155)
  assert.equal(multi.weightedIndex, 115)
  assert.equal(multi.displayIndex, 155)
  assert.equal(multi.excessCostRub, 4200)

  const single = clusters.find((c) => !c.isCluster)
  assert.equal(single.row.id, 'far')
})

test('clusterByGrid uses weightedIndex when no object exceeds 120 and splits when cellPx <= 0', () => {
  const project = (lat, lon) => ({ x: lon * 10, y: lat * 10 })
  const items = [
    { id: 'a', latitude: 55.75, longitude: 37.6, actual_kwh: 90, expected_kwh: 100, index: 90, anomaly_count: 0 },
    { id: 'b', latitude: 55.7501, longitude: 37.6001, actual_kwh: 110, expected_kwh: 100, index: 110, anomaly_count: 0 },
  ]
  const merged = clusterByGrid(items, project, 50)
  assert.equal(merged.length, 1)
  assert.equal(merged[0].isCluster, true)
  assert.equal(merged[0].maxIndex, 110)
  assert.equal(merged[0].weightedIndex, 100)
  assert.equal(merged[0].displayIndex, 100)

  const split = clusterByGrid(items, project, 0)
  assert.equal(split.length, 2)
  assert.ok(split.every((p) => !p.isCluster && p.shifted))
})

test('clusterByGrid keeps the cluster and its bounds at the antimeridian', () => {
  const points = [
    { id: 'east', latitude: 66, longitude: 179.5 },
    { id: 'west', latitude: 67, longitude: -179.5 },
  ]
  const [cluster] = clusterByGrid(points, (lat, lon) => ({ x: unwrapLongitude(lon), y: lat }), 64)
  assert.equal(cluster.count, 2)
  assert.equal(cluster.lon, 180)
  assert.deepEqual(cluster.bounds, [[66, 179.5], [67, 180.5]])
})
