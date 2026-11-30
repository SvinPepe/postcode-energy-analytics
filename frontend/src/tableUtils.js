export function nextSortState(currentKey, currentDir, nextKey, ascByDefaultKeys = ['name']) {
  if (currentKey === nextKey) {
    return { key: currentKey, dir: currentDir === 'desc' ? 'asc' : 'desc' }
  }
  return { key: nextKey, dir: ascByDefaultKeys.includes(nextKey) ? 'asc' : 'desc' }
}

export function sortGlyphFor(activeKey, activeDir, columnKey) {
  if (activeKey !== columnKey) return '⇅'
  return activeDir === 'asc' ? '↑' : '↓'
}

export function ariaSortState(activeKey, activeDir, columnKey) {
  if (activeKey !== columnKey) return 'none'
  return activeDir === 'asc' ? 'ascending' : 'descending'
}

export function buildVisiblePages(current, total) {
  if (total <= 7) return Array.from({ length: total }, (_, idx) => idx + 1)
  const pages = [1]
  if (current > 3) pages.push('...')
  for (let p = Math.max(2, current - 1); p <= Math.min(total - 1, current + 1); p++) {
    pages.push(p)
  }
  if (current < total - 2) pages.push('...')
  pages.push(total)
  return pages
}
