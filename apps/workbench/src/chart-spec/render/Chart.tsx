import { useContext, useEffect, useMemo, useRef, useState } from 'react'
import { press } from '@console/lib/analytics'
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
import { useI18n } from '@console/i18n'
import { useTheme } from '@console/state/theme'
import { chartLegend, chartOption, chartPalette, legendMeasures, legendSwatch, type Drawn } from './option'
import { BoardPalette } from './palette'
import './chart-legend.css'
import { tooltipPosition } from './tooltipPosition'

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

// It is the default export because it is loaded on demand: a conversation with no fence in it
// should not carry a charting library, and this module is where that weight lives.
export default function Chart({
  drawn,
  legendDimension,
  onPick,
}: {
  drawn: Drawn
  legendDimension?: string
  /** What a click on a point means to whoever drew it. The chart does not know. */
  onPick?: (label: string) => void
}) {
  const { choice } = useTheme()
  const { t } = useI18n()
  const palette = useContext(BoardPalette)
  const frame = useRef<HTMLDivElement>(null)
  const host = useRef<HTMLDivElement>(null)
  const chart = useRef<ReturnType<typeof echarts.init> | null>(null)
  const [hidden, setHidden] = useState<ReadonlySet<string>>(() => new Set())
  const [hiddenMeasures, setHiddenMeasures] = useState<ReadonlySet<string>>(() => new Set())
  const entries = useMemo(() => chartLegend(drawn), [drawn])
  const measures = useMemo(() => legendMeasures(drawn), [drawn])
  const allHidden = (entries.length > 0 && entries.every((value) => hidden.has(value))) ||
    (measures.length > 1 && measures.every(({ key }) => hiddenMeasures.has(key)))
  const toggle = (value: string, update = setHidden) => {
    press('chart.legend')
    update((current) => {
      const next = new Set(current)
      if (!next.delete(value)) next.add(value)
      return next
    })
  }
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
      const { componentType, name } = params as { componentType?: string; name?: unknown }
      if (componentType === 'series' && typeof name === 'string' && name) pick.current?.(name)
    })
    // The column is the width, so a collapsed sidebar or a narrower window re-lays-out the axes
    // instead of scaling the picture — the reason a chart is a canvas and not an image.
    const resize = new ResizeObserver(() => {
      created.dispatchAction({ type: 'hideTip' })
      created.resize()
    })
    resize.observe(element)
    // A picture is copied without the pointer's own marks: the tooltip and the axis shadow are a
    // reading aid, not part of the drawing.
    const beforeCapture = () => {
      created.dispatchAction({ type: 'hideTip' })
      created.dispatchAction({ type: 'updateAxisPointer', currTrigger: 'leave' })
    }
    element.addEventListener('wb:capture', beforeCapture)
    const hideOnScroll = () => {
      if (element.matches(':hover')) created.dispatchAction({ type: 'hideTip' })
    }
    window.addEventListener('scroll', hideOnScroll, true)
    return () => {
      window.removeEventListener('scroll', hideOnScroll, true)
      element.removeEventListener('wb:capture', beforeCapture)
      resize.disconnect()
      created.dispose()
      chart.current = null
    }
  }, [])

  // The palette is read from where the chart is, so switching the theme — the page's or the
  // board's — is a reason to draw again.
  useEffect(() => {
    const element = host.current
    if (!element) return
    const option = chartOption(drawn, chartPalette(element), hidden, hiddenMeasures)
    // Cards, previews and panes all clip their content. The floating value lives
    // outside them, with a position still expressed in the chart's coordinates.
    if (option.tooltip && !Array.isArray(option.tooltip)) {
      option.tooltip = { ...option.tooltip, appendTo: 'body', className: 'wb-chart-tooltip',
        transitionDuration: 0, confine: false,
        extraCssText: 'white-space:normal;overflow-wrap:anywhere;max-width:min(28rem,calc(100dvw - 24px));z-index:var(--z-floating)',
        position: (point, _params, _el, _rect, { contentSize }) =>
          tooltipPosition(point, contentSize, element.getBoundingClientRect(), window.visualViewport) }
    }
    chart.current?.setOption(allHidden ? { animation: false } : option, { notMerge: true })
    // The export waits for this: a canvas that exists is not yet a canvas that has been drawn.
    frame.current?.setAttribute('data-drawn', '')
  }, [drawn, choice, palette, hidden, hiddenMeasures, allHidden])

  return (
    <>
      {entries.length > 0 || measures.length > 1 ? (
        <div className="wb-chart-legend">
          {entries.length > 0 && <div className="wb-chart-legend-values" role="group" aria-label={legendDimension
            ? t('workbench.chartDimensionLegend', { dimension: legendDimension })
            : t('workbench.chartLegend')}>
            {entries.map((value, index) => {
              const label = value.trim() ? value : t('workbench.chartLegendBlank')
              return (
                <button key={value} type="button" aria-pressed={!hidden.has(value)} title={label} onClick={() => toggle(value)}>
                  <span className="wb-chart-legend-swatch" style={{ backgroundColor: legendSwatch(index) }} aria-hidden="true" />
                  <span className="wb-chart-legend-label">{label}</span>
                </button>
              )
            })}
          </div>}
          {measures.length > 1 ? (
            <div className="wb-chart-legend-measures" role="group" aria-label={t('workbench.chartMeasureLegend')}>
              {measures.map(({ key, name, type, style }, index) => (
                <button type="button" key={key} title={name} aria-pressed={!hiddenMeasures.has(key)}
                  onClick={() => toggle(key, setHiddenMeasures)}>
                  <span className="wb-chart-legend-mark" data-type={type} data-pattern={style.pattern}
                    style={entries.length ? undefined : { color: legendSwatch(index) }} aria-hidden="true" />
                  <span className="wb-chart-legend-label">{name}</span>
                </button>
              ))}
            </div>
          ) : null}
        </div>
      ) : null}
      <div className="wb-chart-canvas wb-chart-frame" ref={frame}>
        <div className="wb-chart-surface" ref={host} />
        {allHidden ? <div className="wb-chart-legend-empty" role="status">{t('workbench.chartLegendEmpty')}</div> : null}
      </div>
    </>
  )
}
