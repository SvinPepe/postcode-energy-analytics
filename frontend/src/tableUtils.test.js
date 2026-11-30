import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ariaSortState, buildVisiblePages, nextSortState, sortGlyphFor } from './tableUtils.js'

test('nextSortState toggles active column or sets default direction for new column', () => {
  assert.deepEqual(nextSortState('index', 'desc', 'index'), { key: 'index', dir: 'asc' })
  assert.deepEqual(nextSortState('index', 'asc', 'index'), { key: 'index', dir: 'desc' })
  assert.deepEqual(nextSortState('index', 'desc', 'name'), { key: 'name', dir: 'asc' })
  assert.deepEqual(nextSortState('name', 'asc', 'cost_rub'), { key: 'cost_rub', dir: 'desc' })
})

test('sortGlyphFor and ariaSortState reflect active sort column and direction', () => {
  assert.equal(sortGlyphFor('index', 'desc', 'index'), '↓')
  assert.equal(sortGlyphFor('index', 'asc', 'index'), '↑')
  assert.equal(sortGlyphFor('index', 'desc', 'name'), '⇅')
  assert.equal(ariaSortState('index', 'asc', 'index'), 'ascending')
  assert.equal(ariaSortState('index', 'desc', 'index'), 'descending')
  assert.equal(ariaSortState('index', 'desc', 'name'), 'none')
})

test('buildVisiblePages produces compact ellipsis pagination window', () => {
  assert.deepEqual(buildVisiblePages(1, 5), [1, 2, 3, 4, 5])
  assert.deepEqual(buildVisiblePages(1, 29), [1, 2, '...', 29])
  assert.deepEqual(buildVisiblePages(10, 29), [1, '...', 9, 10, 11, '...', 29])
  assert.deepEqual(buildVisiblePages(29, 29), [1, '...', 28, 29])
})
