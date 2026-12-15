import { expect, it } from 'vitest'
import type { DashboardPanel } from '@console/types'
import { addGroupMembers, compactPanels, overlaps, panelPosition, settle } from './dashboard'

function card(id: string, x: number, y: number, w: number, h: number, section = 'orders'): DashboardPanel {
  return { id, x, y, w, h, section, viz: { kind: 'number' } }
}

it('groups matching panels in one move and compacts only the affected grids', () => {
  const group = { id: 'orders', title: 'Orders', dataset: 'orders' }
  const existing = card('existing', 0, 2, 6, 4)
  const a = { ...card('a', 0, 3, 6, 3, ''), dataset: 'orders' }
  const b = { ...card('b', 6, 3, 6, 3, ''), dataset: 'orders' }
  const other = { ...card('c', 0, 6, 12, 3, ''), dataset: 'products' }
  const regional = { ...card('d', 0, 9, 6, 3, ''), dataset: 'orders', timezone: 'Europe/Paris' }
  const untouched = card('e', 0, 8, 6, 3, 'payments')
  const before = [existing, a, b, other, regional, untouched]
  const after = addGroupMembers(before, group, before.map((one) => one.id))
  expect(after).toEqual([existing, { ...a, section: group.id, dataset: undefined, y: 6 },
    { ...b, section: group.id, dataset: undefined, y: 2 }, { ...other, y: 3 }, { ...regional, y: 6 }, untouched])
  expect(after[5]).toBe(untouched)
  expect(a.dataset).toBe('orders')
  expect(addGroupMembers(after, group, ['a', 'b'])).toBe(after)
})

it('closes independent gaps until a spanning panel meets its first occupied column', () => {
  const right = card('right', 6, 0, 6, 3)
  const lowerLeft = card('left', 0, 4, 6, 4)
  const lowerRight = card('lower', 6, 3, 6, 3)
  const wide = card('wide', 0, 8, 12, 3)
  const other = card('other', 0, 12, 12, 3, 'refunds')
  const panels = [wide, lowerLeft, right, other, lowerRight]
  const result = compactPanels(panels, 'orders')
  expect(result).toEqual([{ ...wide, y: 6 }, { ...lowerLeft, y: 0 }, right, other, lowerRight])
  expect(result[3]).toBe(other)
  expect([wide.y, lowerLeft.y]).toEqual([8, 4])
  expect(compactPanels(result, 'orders')).toEqual(result)
})

it('preserves the order of groups using board coordinates when their first card is removed', () => {
  const earlier = card('summary', 0, 3, 12, 3, 'totals')
  const first = card('first', 0, 8, 12, 3)
  const following = card('second', 0, 11, 6, 3)
  const other = card('other', 0, 18, 12, 3, 'refunds')
  const before = [earlier, first, following, other]
  const after = compactPanels(before, 'orders', { removed: first.id })
  expect(after).toEqual([earlier, { ...following, y: 8 }, other])
  expect(panelPosition([after[1]], 6, 3, 12)).toEqual({ x: 6, y: 8, w: 6, h: 3 })
  expect(settle(before, { ...following, y: 0 })).toEqual([earlier, { ...first, y: 11 }, { ...following, y: 8 }, other])
  expect(compactPanels(after, 'orders', { removed: following.id })).toEqual([earlier, other])
})

it('swaps rows in either direction and keeps a resized card under the pointer', () => {
  const first = card('first', 0, 0, 6, 3)
  const second = card('second', 0, 3, 6, 5)
  const peer = card('peer', 6, 0, 6, 5)
  const panels = [first, second, peer]
  const swapped = [{ ...first, y: 5 }, { ...second, y: 0 }, peer]
  expect(settle(panels, { ...first, y: 3 })).toEqual(swapped)
  expect(settle(panels, { ...second, y: 0 })).toEqual(swapped)
  expect(settle(panels, { ...peer, x: -1, w: 14 })).toEqual([
    { ...first, y: 5 }, { ...second, y: 8 }, { ...peer, x: 0, w: 12 },
  ])
})

it('keeps every card supported and collision-free through repeated moves and resizes', () => {
  let panels = Array.from({ length: 16 }, (_, i) => card(String(i), (i % 4) * 3, Math.floor(i / 4) * 3, 3, 3, ''))
  for (let i = 0; i < 48; i++) {
    const moved = panels[(i * 7) % panels.length]
    panels = settle(panels, { ...moved, x: i % 13, y: (i * 11) % 42, h: i % 6 + 1, w: i % 7 + 1 })
    const stable = panels.every((panel) => {
      const peers = panels.filter((other) => other.id !== panel.id)
      return panel.x >= 0 && panel.x + panel.w <= 12 && !peers.some((other) => overlaps(other, panel))
        && (panel.y === 0 || peers.some((other) => overlaps(other, { ...panel, y: panel.y - 1 })))
    })
    expect(stable).toBe(true)
    expect(compactPanels(panels)).toEqual(panels)
  }
})
