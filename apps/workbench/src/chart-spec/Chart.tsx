import { useEffect, useRef } from 'react'
import * as echarts from 'echarts/core'
import { BarChart, LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { useTheme } from '@console/state/theme'
import { chartOption, chartPalette, type DrawnKind } from './option'

// Only what a fence can draw is registered. The whole of echarts is about a megabyte, and this
// app draws a table and a single number itself rather than pay for the parts that do.
echarts.use([BarChart, LineChart, GridComponent, TooltipComponent, CanvasRenderer])

// A drawing is a canvas, not a DOM tree: what it is given is the numbers and their labels, and
// the only two things it has to get right by itself are its size and its colours.
//
// It is the default export because it is loaded on demand: a conversation with no fence in it
// should not carry a charting library, and this module is where that weight lives.
export default function Chart({
  kind,
  labels,
  values,
}: {
  kind: DrawnKind
  labels: string[]
  values: number[]
}) {
  const { choice } = useTheme()
  const host = useRef<HTMLDivElement>(null)
  const chart = useRef<ReturnType<typeof echarts.init> | null>(null)

  // One instance for the life of the block: it owns a canvas, and rebuilding it on every render
  // would throw the drawing away and lay it out again for nothing.
  useEffect(() => {
    const element = host.current
    if (!element) return
    const created = echarts.init(element, undefined, { renderer: 'canvas' })
    chart.current = created
    // The column is the width, so a collapsed sidebar or a narrower window re-lays-out the axes
    // instead of scaling the picture — the reason a chart is a canvas and not an image.
    const resize = new ResizeObserver(() => created.resize())
    resize.observe(element)
    return () => {
      resize.disconnect()
      created.dispose()
      chart.current = null
    }
  }, [])

  // The palette is read from the page, so switching the theme is a reason to draw again.
  useEffect(() => {
    chart.current?.setOption(chartOption({ kind, labels, values, palette: chartPalette() }), {
      notMerge: true,
    })
  }, [kind, labels, values, choice])

  return <div className="wb-chart-canvas" ref={host} />
}
