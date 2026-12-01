/**
 * Unwraps antimeridian longitudes so Chukotka stays adjacent to eastern Russia
 * in EPSG:3857 instead of wrapping across -180/+180.
 */
export function unwrapLongitude(lon) {
  return lon < -20 ? lon + 360 : lon
}

function unwrapRing(ring) {
  return ring.map(([lon, lat, ...rest]) => [unwrapLongitude(lon), lat, ...rest])
}

/** Returns a shallow-cloned GeoJSON feature with unwrapped longitudes. */
export function unwrapFeature(feature) {
  const { geometry } = feature
  if (!geometry) return feature
  if (geometry.type === 'Polygon') {
    return {
      ...feature,
      geometry: {
        ...geometry,
        coordinates: geometry.coordinates.map(unwrapRing),
      },
    }
  }
  if (geometry.type === 'MultiPolygon') {
    return {
      ...feature,
      geometry: {
        ...geometry,
        coordinates: geometry.coordinates.map((poly) => poly.map(unwrapRing)),
      },
    }
  }
  return feature
}

function ringBBoxArea(ring) {
  let minX = Infinity
  let maxX = -Infinity
  let minY = Infinity
  let maxY = -Infinity
  for (const [x, y] of ring) {
    if (x < minX) minX = x
    if (x > maxX) maxX = x
    if (y < minY) minY = y
    if (y > maxY) maxY = y
  }
  return {
    area: Math.max(0, (maxX - minX) * (maxY - minY)),
    center: [(minY + maxY) / 2, (minX + maxX) / 2],
    bounds: [
      [minY, minX],
      [maxY, maxX],
    ],
  }
}

/**
 * Picks a stable [lat, lon] anchor on the largest mainland polygon of a region
 * feature, plus full geographic bounds [[south, west], [north, east]].
 */
export function featureGeoSummary(feature) {
  const unwrapped = unwrapFeature(feature)
  const polys =
    unwrapped.geometry?.type === 'Polygon'
      ? [unwrapped.geometry.coordinates]
      : unwrapped.geometry?.type === 'MultiPolygon'
        ? unwrapped.geometry.coordinates
        : []
  let bestArea = -1
  let anchor = null
  let south = Infinity
  let north = -Infinity
  let west = Infinity
  let east = -Infinity
  for (const poly of polys) {
    if (!poly.length || !poly[0].length) continue
    const summary = ringBBoxArea(poly[0])
    south = Math.min(south, summary.bounds[0][0])
    west = Math.min(west, summary.bounds[0][1])
    north = Math.max(north, summary.bounds[1][0])
    east = Math.max(east, summary.bounds[1][1])
    if (summary.area > bestArea) {
      bestArea = summary.area
      anchor = summary.center
    }
  }
  return {
    anchor,
    bounds: south < north ? [[south, west], [north, east]] : null,
  }
}

/**
 * Separates markers that sit nearly on the same coordinates (for example,
 * closely spaced demo buildings in a city) in a compact deterministic ring.
 */
export function spreadMarkers(items, thresholdDeg = 0.0025, radiusDeg = 0.0045) {
  const valid = items.filter((item) => item.latitude != null && item.longitude != null)
  const buckets = new Map()
  for (const item of valid) {
    const keyLat = Math.round(item.latitude / thresholdDeg)
    const keyLon = Math.round(item.longitude / thresholdDeg)
    const key = `${keyLat}:${keyLon}`
    if (!buckets.has(key)) buckets.set(key, [])
    buckets.get(key).push(item)
  }
  const result = []
  for (const group of buckets.values()) {
    if (group.length === 1) {
      result.push({ row: group[0], lat: group[0].latitude, lon: group[0].longitude, shifted: false })
      continue
    }
    const baseLat = group.reduce((sum, item) => sum + item.latitude, 0) / group.length
    const baseLon = group.reduce((sum, item) => sum + item.longitude, 0) / group.length
    const cosLat = Math.max(0.25, Math.cos((baseLat * Math.PI) / 180))
    group.forEach((row, idx) => {
      const angle = (2 * Math.PI * idx) / group.length - Math.PI / 2
      const ringRadius = radiusDeg * (1 + Math.floor(idx / 8) * 0.65)
      result.push({
        row,
        lat: baseLat + Math.sin(angle) * ringRadius,
        lon: baseLon + (Math.cos(angle) * ringRadius) / cosLat,
        shifted: true,
      })
    })
  }
  return result
}

/**
 * Groups nearby map objects into pixel-grid clusters for a given zoom level.
 * When a cluster contains an object above 120, its displayIndex elevates to
 * maxIndex so anomalies remain visible at macro zoom levels.
 */
export function clusterByGrid(items, projectFn, cellPx = 56) {
  const valid = items.filter((item) => item.latitude != null && item.longitude != null)
  if (!valid.length) return []
  if (cellPx <= 0) {
    return spreadMarkers(valid, 0.003, 0.0052).map((point) => ({
      isCluster: false,
      id: point.row.id || point.row.branch_id,
      row: point.row,
      lat: point.lat,
      lon: point.lon,
      shifted: point.shifted,
    }))
  }

  const buckets = new Map()
  for (const item of valid) {
    const point = projectFn(item.latitude, item.longitude)
    if (!point || !Number.isFinite(point.x) || !Number.isFinite(point.y)) continue
    const cellX = Math.floor(point.x / cellPx)
    const cellY = Math.floor(point.y / cellPx)
    const key = `${cellX}:${cellY}`
    if (!buckets.has(key)) buckets.set(key, [])
    buckets.get(key).push(item)
  }

  const out = []
  for (const group of buckets.values()) {
    if (group.length === 1) {
      const single = group[0]
      out.push({
        isCluster: false,
        id: single.id || single.branch_id,
        row: single,
        lat: single.latitude,
        lon: single.longitude,
        shifted: false,
      })
      continue
    }

    let latSum = 0
    let lonSum = 0
    let south = Infinity
    let north = -Infinity
    let west = Infinity
    let east = -Infinity
    let actualSum = 0
    let expectedSum = 0
    let hasActual = false
    let hasExpected = false
    let qtySum = 0
    let hasQty = false
    let costSum = 0
    let hasCost = false
    let excessCostSum = 0
    let anomalyCount = 0
    let maxIndex = null
    let fallbackIndexSum = 0
    let fallbackIndexCount = 0

    for (const item of group) {
      const longitude = unwrapLongitude(item.longitude)
      latSum += item.latitude
      lonSum += longitude
      if (item.latitude < south) south = item.latitude
      if (item.latitude > north) north = item.latitude
      if (longitude < west) west = longitude
      if (longitude > east) east = longitude
      if (item.actual_kwh != null) {
        actualSum += Number(item.actual_kwh)
        hasActual = true
      }
      if (item.expected_kwh != null) {
        expectedSum += Number(item.expected_kwh)
        hasExpected = true
      }
      if (item.quantity != null) {
        qtySum += Number(item.quantity)
        hasQty = true
      }
      if (item.cost_rub != null) {
        costSum += Number(item.cost_rub)
        hasCost = true
      }
      excessCostSum += Number(item.excess_cost_rub) || 0
      anomalyCount += Number(item.anomaly_count) || 0
      if (item.index != null) {
        const idx = Number(item.index)
        maxIndex = maxIndex == null ? idx : Math.max(maxIndex, idx)
        fallbackIndexSum += idx
        fallbackIndexCount += 1
      }
    }

    const weightedIndex =
      hasActual && hasExpected && expectedSum > 0
        ? Math.round((actualSum * 1000) / expectedSum) / 10
        : fallbackIndexCount > 0
          ? Math.round((fallbackIndexSum / fallbackIndexCount) * 10) / 10
          : null
    const displayIndex = maxIndex != null && maxIndex > 120 ? maxIndex : weightedIndex

    out.push({
      isCluster: true,
      id: `cluster:${group.map((i) => i.id || i.branch_id).slice(0, 3).join(',')}:${group.length}`,
      lat: latSum / group.length,
      lon: lonSum / group.length,
      bounds: [
        [south, west],
        [north, east],
      ],
      items: group,
      count: group.length,
      weightedIndex,
      maxIndex,
      displayIndex,
      anomalyCount,
      actualKwh: hasActual ? actualSum : null,
      expectedKwh: hasExpected ? expectedSum : null,
      quantity: hasQty ? qtySum : null,
      costRub: hasCost ? costSum : null,
      excessCostRub: excessCostSum,
    })
  }
  return out
}
