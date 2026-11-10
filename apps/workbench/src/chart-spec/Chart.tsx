import { useEffect, useRef } from 'react'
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
import { GridComponent, LegendComponent, MarkLineComponent, TooltipComponent, VisualMapComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { useTheme } from '@console/state/theme'
import { chartOption, chartPalette, type Drawn } from './option'
import type { ChartPanel } from './spec'
import type { ReportData } from './report-data'
import { attainmentRows, reportChartOption } from './report-option'
import { reportFigure, reportStatus } from '@console/lib/report'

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
  panel,
  reportData,
  headers = [],
  locale = 'en',
}: {
  drawn: Drawn
  panel?: ChartPanel
  reportData?: ReportData
  headers?: string[]
  locale?: string
  /** What a click on a point means to whoever drew it. The chart does not know. */
  onPick?: (label: string) => void
}) {
  const { choice } = useTheme()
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
    return () => {
      resize.disconnect()
      created.dispose()
      chart.current = null
    }
  }, [])

  // The palette is read from the page, so switching the theme is a reason to draw again.
  useEffect(() => {
    const base = chartOption(drawn, chartPalette())
    const option = panel?.report && reportData ? reportChartOption(drawn, panel, reportData, headers, locale, base) : base
    chart.current?.setOption(option, { notMerge: true })
  }, [drawn, choice, panel, reportData, headers, locale])

  const preset = panel?.report?.preset
  const height = panel?.report ? panel.report.height ?? (preset === 'products' || preset === 'productRoas' ? 340 : preset === 'regions' ? 320 : preset === 'retention' ? 300 : preset === 'attainment' ? 220 : 280) : undefined
  return <div className={panel?.report ? 'wb-report' : undefined}>
    {preset === 'attainment' && panel && reportData ? attainmentRows(panel, reportData).map((row) => {
      const metric = panel.report!.metrics[panel.report!.attainment!.actual]
      const badge = reportStatus(row.real, locale, metric.maturity?.days)
      return <p className="wb-report-summary" key={row.name}>
        {row.name}：D7 {reportFigure(row.real.value, metric)} / {locale === 'zh' ? '目标' : 'Target'} {reportFigure(row.goal.value, { kind: 'roas' })}，{locale === 'zh' ? '达成' : 'Attainment'} {reportFigure(row.achieved, { kind: 'roas' })}
        {badge ? <span className="wb-report-badge">{badge}</span> : null}
      </p>
    }) : null}
    <div className={`wb-chart-canvas${panel?.report ? ' wb-report' : ''}`} style={height ? { height } : undefined} ref={host} />
  </div>
}
