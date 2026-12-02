import { useContext, useEffect, useRef } from 'react'
import * as echarts from 'echarts/core'
import {
  BarChart,
  BoxplotChart,
  FunnelChart,
  GaugeChart,
  HeatmapChart,
  LineChart,
  PieChart,
  RadarChart,
  SankeyChart,
  ScatterChart,
  SunburstChart,
} from 'echarts/charts'
import {
  GridComponent,
  LegendComponent,
  MarkLineComponent,
  TooltipComponent,
  VisualMapComponent,
} from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { useTheme } from '@console/state/theme'
import { chartOption, chartPalette, type Drawn } from './option'
import { BoardPalette } from './palette'

// Only what a fence can draw is registered. The whole of echarts is about a megabyte, and this
// app draws a table and a single number itself rather than pay for the parts that do.
echarts.use([
  BarChart,
  LineChart,
  PieChart,
  SunburstChart,
  FunnelChart,
  RadarChart,
  HeatmapChart,
  SankeyChart,
  ScatterChart,
  BoxplotChart,
  GaugeChart,
  GridComponent,
  LegendComponent,
  // A target or an average drawn across a plot: a board's reference lines.
  MarkLineComponent,
  TooltipComponent,
  VisualMapComponent,
  CanvasRenderer,
])

// A drawing is a canvas, not a DOM tree: what it is given is the numbers and their labels, and
// the only two things it has to get right by itself are its size and its colours.
//
// It is the default export because it is loaded on demand: a conversation with no fence in it
// should not carry a charting library, and this module is where that weight lives.
export default function Chart({
  drawn,
  onPick,
}: {
  drawn: Drawn
  /** What a click on a point means to whoever drew it. The chart does not know. */
  onPick?: (label: string) => void
}) {
  const { choice } = useTheme()
  const palette = useContext(BoardPalette)
  const host = useRef<HTMLDivElement>(null)
  const chart = useRef<ReturnType<typeof echarts.init> | null>(null)
  // The handler is read at click time rather than bound once: the card around this chart re-renders
  // whenever the dashboard's address changes, and a stale closure would filter on an old value.
  const pick = useRef(onPick)
  pick.current = onPick

  // One instance for the life of the block: it owns a canvas, and rebuilding it on every render
  // would throw the drawing away and lay it out again for nothing.
  useEffect(() => {
    const element = host.current
    if (!element) return
    const created = echarts.init(element, undefined, { renderer: 'canvas' })
    chart.current = created
    created.on('click', (params) => {
      const name = (params as { name?: unknown }).name
      if (typeof name === 'string' && name) pick.current?.(name)
    })
    // The column is the width, so a collapsed sidebar or a narrower window re-lays-out the axes
    // instead of scaling the picture — the reason a chart is a canvas and not an image.
    const resize = new ResizeObserver(() => created.resize())
    resize.observe(element)
    // A picture is copied without the pointer's own marks: the tooltip and the axis shadow are a
    // reading aid, not part of the drawing.
    const beforeCapture = () => {
      created.dispatchAction({ type: 'hideTip' })
      created.dispatchAction({ type: 'updateAxisPointer', currTrigger: 'leave' })
    }
    element.addEventListener('wb:capture', beforeCapture)
    return () => {
      element.removeEventListener('wb:capture', beforeCapture)
      resize.disconnect()
      created.dispose()
      chart.current = null
    }
  }, [])

  // The palette is read from where the chart is, so switching the theme — the page's or the
  // board's — is a reason to draw again.
  useEffect(() => {
    chart.current?.setOption(chartOption(drawn, chartPalette(host.current)), { notMerge: true })
    // The export waits for this: a canvas that exists is not yet a canvas that has been drawn.
    host.current?.setAttribute('data-drawn', '')
  }, [drawn, choice, palette])

  return <div className="wb-chart-canvas" ref={host} />
}
