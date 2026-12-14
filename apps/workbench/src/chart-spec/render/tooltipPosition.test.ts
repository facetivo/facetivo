import { expect, it } from 'vitest'
import { tooltipPosition } from './tooltipPosition'

it('flips both axes before the point reaches the lower right of a narrow viewport', () => {
  const chart = { left: 30, top: 80 }
  const viewport = { width: 320, height: 480, offsetLeft: 0, offsetTop: 0 }
  const point = [270, 375]
  const [x, y] = tooltipPosition(point, [180, 130], chart, viewport)
  expect(x + 180).toBeLessThan(point[0])
  expect(y + 130).toBeLessThan(point[1])
  expect(x + chart.left).toBeGreaterThanOrEqual(12)
  expect(y + chart.top).toBeGreaterThanOrEqual(12)
})

it('keeps a wide tooltip inside the visual viewport even when the chart is partly offscreen', () => {
  const chart = { left: -55, top: -40 }
  const viewport = { width: 300, height: 340, offsetLeft: 18, offsetTop: 32 }
  const [x, y] = tooltipPosition([145, 90], [276, 128], chart, viewport)
  expect(x + chart.left).toBe(30)
  expect(y + chart.top).toBeGreaterThanOrEqual(44)
  expect(y + chart.top + 128).toBeLessThanOrEqual(360)
})
