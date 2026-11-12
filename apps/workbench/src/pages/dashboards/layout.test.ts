import type { DashboardPanel } from '@console/types'
import { overlaps } from './dashboard'
import { contentLayout } from './layout'

function equal(actual: unknown, expected: unknown, label: string) {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) throw new Error(`${label}: ${JSON.stringify(actual)} != ${JSON.stringify(expected)}`)
}
function check(ok: unknown, label: string) { if (!ok) throw new Error(label) }
const grid = { columns: 12, rowHeight: 32, gap: 12 }
function panel(id: string, x: number, y: number, w: number, h: number): DashboardPanel {
  return { id, x, y, w, h, sql: 'SELECT existing_values FROM ads', viz: { kind: 'table' }, format: { fields: { spend: { unit: 'currency' } } } }
}
const panels = [panel('a', 0, 0, 6, 12), panel('b', 6, 0, 6, 12), panel('c', 0, 12, 12, 9)]
const original = JSON.stringify(panels)
const result = contentLayout(panels, { a: 317, b: 177, c: 313 }, grid)
equal(result.map(({ id, x, y, w, h }) => ({ id, x, y, w, h })), [
  { id: 'a', x: 0, y: 0, w: 6, h: 8 },
  { id: 'b', x: 6, y: 0, w: 6, h: 5 },
  { id: 'c', x: 0, y: 8, w: 12, h: 8 },
], 'measured heights compact grid occupancy, not just the visible border')
for (const [at, card] of result.entries()) {
  check(!result.slice(at + 1).some((next) => overlaps(card, next)), 'cards never overlap')
  equal(card.sql, panels[at].sql, 'layout leaves SQL unchanged')
  equal(card.viz, panels[at].viz, 'layout leaves chart kind and series unchanged')
  equal(card.format, panels[at].format, 'layout leaves formats unchanged')
}
equal(JSON.stringify(panels), original, 'layout does not mutate panels')
const smaller = contentLayout(panels, { a: 96, b: 96, c: 313 }, grid)
equal(smaller.map((one) => one.y), [0, 0, 3], 'content shrinking closes old row gaps')
const bigger = contentLayout(panels, { a: 500, b: 96, c: 313 }, grid)
equal(bigger.map((one) => one.y), [0, 0, 12], 'content growth pushes following cards clear')
const fixed = { ...panels[0], viz: { ...panels[0].viz, heightMode: 'fixed' as const } }
equal(contentLayout([fixed], { a: 50 }, grid)[0].h, 12, 'manual resize is not overridden by content height')
const restored = { ...fixed, viz: { ...fixed.viz, heightMode: 'content' as const } }
equal(contentLayout([restored], { a: 50 }, grid)[0].h, 2, 'fit-to-content restores automatic height')
equal(contentLayout([panels[0]], {}, grid)[0].h, 12, 'unmeasured cards keep their current slot')
equal(contentLayout([panels[0]], { a: 120 }, { columns: 6, rowHeight: 38, gap: 12 })[0].h, 3, 'custom grid dimensions used consistently')
console.log('Content-height layout and unchanged-query regressions passed')
