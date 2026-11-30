import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderAnswer } from './assistantMarkdown.js'
test('Markdown supports readable tables and does not execute model HTML or fetch images', () => {
  const result = renderAnswer(
    '## Расход\n\n|Ресурс|Сумма|\n|---|---|\n|Вода|28 ₽|\n\n<script>alert(1)</script>\n\n![тайный запрос](https://evil.example/pixel)\n\n[опасно](javascript:alert(1))\n\n[Источник](https://example.org/report)',
  )
  assert.match(result, /<table>/)
  assert.match(result, /28 ₽/)
  assert.doesNotMatch(result, /<script|<img|href="javascript:/)
  assert.match(result, /rel="noreferrer noopener"/)
})
test('source labels and directory names stay escaped', () => {
  const result = renderAnswer(
    '[calculation] possible_effect\n\n' + 'branch-a',
    [{ branch_id: 'branch-a', name: '<img src=x onerror=alert(1)>' }],
  )
  assert.match(result, /Расчёт расхода/)
  assert.match(result, /возможный эффект/)
  assert.doesNotMatch(result, /<img/)
  assert.match(result, /&lt;img/)
})
