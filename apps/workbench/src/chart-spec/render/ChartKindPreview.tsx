import { useEffect, useRef } from 'react'
import { useTheme } from '@console/state/theme'
import type { ChartKind } from '../model/spec'
import { chartPalette, type Palette } from './option'

const width = 96
const height = 44

type Point = [number, number]
type DataChartKind = Exclude<ChartKind, 'text'>

function drawPreview(ctx: CanvasRenderingContext2D, palette: Palette, kind: DataChartKind) {
  const { stroke, line, ink, hues } = palette
  const [primary, secondary, tertiary, fourth] = hues

  const rect = (x: number, y: number, w: number, h: number, color = primary) => {
    ctx.fillStyle = color
    ctx.fillRect(x, y, w, h)
  }

  const path = (points: Point[], color: string, options: { fill?: boolean; alpha?: number; weight?: number } = {}) => {
    ctx.beginPath()
    points.forEach(([x, y], index) => index === 0 ? ctx.moveTo(x, y) : ctx.lineTo(x, y))
    ctx.globalAlpha = options.alpha ?? 1
    if (options.fill) {
      ctx.fillStyle = color
      ctx.fill()
    } else {
      ctx.strokeStyle = color
      ctx.lineWidth = options.weight ?? 1
      ctx.stroke()
    }
    ctx.globalAlpha = 1
  }

  const grid = () => {
    for (const y of [9.5, 23.5, 37.5]) path([[10, y], [86, y]], line)
  }

  const ring = (inner: number, outer: number, parts: number[], colors: string[]) => {
    let start = -Math.PI / 2
    parts.forEach((part, index) => {
      const end = start + part * Math.PI * 2
      ctx.beginPath()
      ctx.arc(48, 22, outer, start + 0.025, end - 0.025)
      ctx.arc(48, 22, inner, end - 0.025, start + 0.025, true)
      ctx.fillStyle = colors[index]
      ctx.fill()
      start = end
    })
  }

  const draw: Record<DataChartKind, () => void> = {
    bar: () => {
      grid()
      const values = [14, 26, 20, 31, 24]
      values.forEach((value, index) => rect(16 + index * 14, 37 - value, 9, value))
    },
    line: () => {
      grid()
      path([[13, 32], [29, 21], [45, 27], [63, 10], [83, 15]], stroke, { weight: 2.5 })
    },
    area: () => {
      grid()
      const points: Point[] = [[13, 31], [30, 19], [46, 25], [64, 9], [83, 13]]
      path([[13, 37], ...points, [83, 37]], stroke, { fill: true, alpha: 0.28 })
      path(points, stroke, { weight: 2 })
    },
    pie: () => ring(0, 18, [0.43, 0.27, 0.18, 0.12], hues),
    sunburst: () => {
      ring(0, 9, [0.55, 0.45], [primary, secondary])
      ring(10, 20, [0.32, 0.23, 0.20, 0.25], [primary, fourth, tertiary, secondary])
    },
    funnel: () => {
      const widths = [72, 58, 42, 28, 16]
      widths.slice(0, -1).forEach((top, index) => {
        const bottom = widths[index + 1]
        const y = 5 + index * 9
        path([[48 - top / 2, y], [48 + top / 2, y], [48 + bottom / 2, y + 7], [48 - bottom / 2, y + 7]], hues[index], { fill: true })
      })
    },
    radar: () => {
      const polygon = (values: number[]): Point[] => values.map((value, index) => {
        const angle = index * Math.PI * 2 / values.length - Math.PI / 2
        return [48 + Math.cos(angle) * value, 23 + Math.sin(angle) * value]
      })
      for (const radius of [6, 12, 19]) {
        const points = polygon(Array<number>(5).fill(radius))
        path([...points, points[0]], line)
      }
      const values = polygon([17, 13, 16, 9, 16])
      path(values, primary, { fill: true, alpha: 0.3 })
      path([...values, values[0]], primary, { weight: 1.5 })
    },
    heatmap: () => {
      const strengths = [0.2, 0.45, 0.72, 0.96, 0.55, 0.4, 0.8, 1, 0.56, 0.33, 0.08, 0.5, 0.68, 0.42, 0.18]
      strengths.forEach((alpha, index) => {
        ctx.globalAlpha = alpha
        rect(15 + (index % 5) * 14, 6 + Math.floor(index / 5) * 11, 12, 9)
      })
      ctx.globalAlpha = 1
    },
    pivot: () => {
      rect(13, 6, 70, 6)
      rect(13, 14, 17, 24, line)
      for (const x of [34, 51, 68]) {
        for (const y of [14, 22, 30]) rect(x, y, 15, 6, y === 30 ? secondary : line)
      }
    },
    waterfall: () => {
      grid()
      const steps = [[37, 23], [23, 14], [14, 21], [21, 9], [37, 9]]
      steps.forEach(([start, end], index) => {
        const x = 14 + index * 15
        rect(x, Math.min(start, end), 10, Math.abs(start - end), index === 4 ? primary : end < start ? secondary : tertiary)
        if (index < 4) path([[x + 10, end + 0.5], [x + 15, end + 0.5]], line)
      })
    },
    sankey: () => {
      const flow = (from: number, to: number, w: number, color: string) => {
        ctx.beginPath()
        ctx.moveTo(17, from)
        ctx.bezierCurveTo(45, from, 51, to, 79, to)
        ctx.lineWidth = w
        ctx.strokeStyle = color
        ctx.globalAlpha = 0.38
        ctx.stroke()
        ctx.globalAlpha = 1
      }
      flow(10, 10, 9, primary)
      flow(18, 34, 7, primary)
      flow(33, 18, 7, secondary)
      rect(12, 5, 5, 17)
      rect(12, 29, 5, 8, secondary)
      rect(79, 5, 5, 17, fourth)
      rect(79, 30, 5, 8, tertiary)
    },
    boxplot: () => {
      grid()
      const boxes = [[13, 31, 18, 27, 22], [7, 28, 12, 24, 16], [12, 37, 17, 29, 25], [6, 25, 10, 21, 13]]
      boxes.forEach(([min, max, top, bottom, med], index) => {
        const x = 21 + index * 17
        path([[x, min], [x, max]], primary)
        path([[x - 3, min], [x + 3, min]], primary)
        path([[x - 3, max], [x + 3, max]], primary)
        rect(x - 5, top, 10, bottom - top)
        rect(x - 5, med, 10, 1, palette.surface)
      })
    },
    gauge: () => {
      const start = 5 * Math.PI / 6
      const end = 13 * Math.PI / 6
      const arc = (end: number, color: string) => {
        ctx.beginPath()
        ctx.arc(48, 25, 18, start, end)
        ctx.strokeStyle = color
        ctx.lineWidth = 5
        ctx.stroke()
      }
      arc(end, line)
      arc(start + (end - start) * 0.72, primary)
      ctx.fillStyle = ink
      ctx.font = '600 13px system-ui, sans-serif'
      ctx.textAlign = 'center'
      ctx.fillText('72', 48, 30)
    },
    scatter: () => {
      grid()
      const points = [[15, 30], [24, 32], [31, 22], [42, 26], [45, 16], [55, 20], [62, 11], [67, 22], [79, 8], [81, 17]]
      for (const [x, y] of points) {
        ctx.beginPath()
        ctx.arc(x, y, 2.3, 0, 2 * Math.PI)
        ctx.fillStyle = primary
        ctx.fill()
      }
    },
    histogram: () => {
      grid()
      const counts = [6, 14, 23, 31, 23, 12, 5]
      counts.forEach((count, index) => rect(13 + index * 10, 37 - count, 9, count))
    },
    divergingBar: () => {
      path([[45.5, 4], [45.5, 41]], line)
      rect(46, 6, 33, 6)
      rect(18, 15, 27, 6, secondary)
      rect(46, 24, 21, 6)
      rect(27, 33, 18, 6, secondary)
    },
    table: () => {
      rect(13, 6, 70, 6)
      for (const y of [18, 26, 34]) {
        for (const x of [15, 40, 65]) rect(x, y, x === 15 ? 17 : 12, 2, line)
        path([[13, y + 5.5], [83, y + 5.5]], line)
      }
    },
    number: () => {
      ctx.fillStyle = ink
      ctx.font = '600 23px system-ui, sans-serif'
      ctx.textAlign = 'center'
      ctx.fillText('2,480', 48, 30)
    },
  }
  draw[kind]()
}

export function ChartKindPreview({ kind }: { kind: DataChartKind }) {
  const ref = useRef<HTMLCanvasElement>(null)
  const { choice } = useTheme()

  useEffect(() => {
    const canvas = ref.current
    if (!canvas || typeof CanvasRenderingContext2D === 'undefined') return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.setTransform(2, 0, 0, 2, 0, 0)
    ctx.clearRect(0, 0, width, height)
    drawPreview(ctx, chartPalette(canvas), kind)
  }, [kind, choice])

  return <canvas ref={ref} width={width * 2} height={height * 2} aria-hidden="true" />
}
