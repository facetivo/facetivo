import type { EChartsOption } from 'echarts'
import type { DatasetAnswer } from '@console/types'
import { numberTone, panelNumberFormat, type NumberFormat } from '@console/lib/number-format'
import type { ChartViz, PanelFormat } from './spec'
import type { Drawn, Palette } from './option'
import { dashboardFigure } from './format'

export const CHART_COLORS = ['#2E5F8A', '#E08A3C', '#4C9A5A', '#7FA8C9', '#A87CA0']
export const STANDARD_PALETTE: Palette = {
  stroke: CHART_COLORS[0], text: '#43536A', line: '#D8E0E9',
  surface: '#fff', ink: '#26384A', hues: CHART_COLORS,
}

/** Bind this panel's display settings to the selected returned keys; never compute values. */
export function drawingFormats(drawn: Drawn, viz: ChartViz, answer: DatasetAnswer, panelFormat?: PanelFormat): (NumberFormat | undefined)[] {
  const keys = viz.series?.map((one) => one.key) ?? (viz.y ? [viz.y] : [])
  const format = (key: string | undefined) => panelNumberFormat(panelFormat, key)
  if (drawn.shape === 'points') return keys.slice(0, 2).map(format)
  if (drawn.shape === 'boxes') return answer.columns.slice(1, 6).map(format)
  if (drawn.shape === 'gauge') return [format(answer.columns[0])]
  if (drawn.shape === 'cartesian') return drawn.series.map((_, at) => format(keys[viz.split ? 0 : at]))
  return keys.length ? keys.map(format) : [format(undefined)]
}

function escape(value: unknown): string {
  return String(value ?? '').replace(/[&<>"']/g, (char) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char]!)
}
function commonFormat(formats: (NumberFormat | undefined)[]): NumberFormat | undefined {
  return formats.length && formats.every((one) => JSON.stringify(one) === JSON.stringify(formats[0])) ? formats[0] : undefined
}

/** Only styling and formatter callbacks. Series data, axis limits and chart kinds stay unchanged. */
export function standardChartOption(base: EChartsOption, drawn: Drawn, formats: (NumberFormat | undefined)[], locale = 'en'): EChartsOption {
  const display = (value: unknown, at = 0) => dashboardFigure(value, formats.length === 1 ? formats[0] : formats[at], locale)
  const axisFormat = (horizontal: boolean, at: number) => {
    if (drawn.shape === 'points') return formats[horizontal ? 0 : 1]
    if (drawn.shape === 'cartesian') return commonFormat(formats.filter((_, index) => drawn.series[index].axis === (at === 0 ? 'left' : 'right')))
    return commonFormat(formats)
  }
  const axis = (raw: EChartsOption['xAxis'] | EChartsOption['yAxis'], horizontal: boolean) => {
    if (!raw) return raw
    const items = (Array.isArray(raw) ? raw : [raw]) as Record<string, unknown>[]
    const updated = items.map((one, at) => ({
      ...one,
      axisLine: { ...(one.axisLine as Record<string, unknown> ?? {}), lineStyle: { color: '#D8E0E9' } },
      axisTick: { show: false },
      axisLabel: { ...(one.axisLabel as Record<string, unknown> ?? {}), color: '#43536A', fontSize: 11.5, margin: 10,
        ...(one.type === 'value' ? { formatter: (value: unknown) => dashboardFigure(value, axisFormat(horizontal, at), locale) } : {}) },
      splitLine: { show: !horizontal && one.type === 'value', lineStyle: { color: '#EEF2F7' } },
    }))
    return (Array.isArray(raw) ? updated : updated[0]) as typeof raw
  }
  const original = (Array.isArray(base.series) ? base.series : base.series ? [base.series] : []) as Record<string, unknown>[]
  const series = original.map((one, at) => {
    const type = one.type
    const color = CHART_COLORS[drawn.shape === 'waterfall' ? 0 : at % CHART_COLORS.length]
    const guide = drawn.shape === 'waterfall' && one.silent === true
    const metricAt = drawn.shape === 'waterfall' ? 0 : at
    return {
      ...one,
      ...(one.color !== undefined ? { color: CHART_COLORS } : {}),
      ...(type === 'bar' && !guide ? { itemStyle: { ...(one.itemStyle as Record<string, unknown> ?? {}), color, borderRadius: [3, 3, 0, 0] }, barMaxWidth: 36 } : {}),
      ...(type === 'line' ? { itemStyle: { ...(one.itemStyle as Record<string, unknown> ?? {}), color },
        lineStyle: { ...(one.lineStyle as Record<string, unknown> ?? {}), color, width: 2.5 },
        smooth: 0.3, symbol: 'circle', symbolSize: 7 } : {}),
      ...(type === 'gauge' ? {
        detail: { ...(one.detail as Record<string, unknown> ?? {}), formatter: (value: unknown) => display(value) },
        axisLabel: { ...(one.axisLabel as Record<string, unknown> ?? {}), formatter: (value: unknown) => display(value) },
      } : {}),
      ...(['bar', 'line', 'funnel', 'heatmap', 'pie'].includes(String(type)) ? {
        label: { ...(one.label as Record<string, unknown> ?? {}), show: !guide, color: type === 'heatmap' ? '#26384A' : color, fontSize: 11.5,
          rich: { good: { color: '#4C9A5A' }, bad: { color: '#D35454' } },
          formatter: (params: { value: unknown; name?: string; dataIndex: number }) => {
            const raw = drawn.shape === 'waterfall' ? drawn.values[params.dataIndex]
              : Array.isArray(params.value) ? params.value[params.value.length - 1] : params.value
            if (raw === null || raw === undefined || raw === 0) return ''
            const text = display(raw, metricAt)
            const tone = numberTone(raw, formats.length === 1 ? formats[0] : formats[metricAt])
            const value = tone ? `{${tone}|${text}}` : text
            return type === 'pie' || type === 'funnel' ? `${params.name ?? ''}: ${value}` : value
          } }, labelLayout: { hideOverlap: true },
      } : {}),
    }
  })
  const tooltip = base.tooltip && !Array.isArray(base.tooltip) ? base.tooltip : {}
  const legend = base.legend && !Array.isArray(base.legend) ? {
    ...base.legend, top: 0, icon: 'roundRect', itemWidth: 12, itemHeight: 8, itemGap: 20,
    textStyle: { color: '#43536A', fontSize: 12 },
  } : base.legend
  const visualMap = base.visualMap && !Array.isArray(base.visualMap) ? {
    ...base.visualMap, formatter: (value: unknown) => display(value),
  } : base.visualMap
  return {
    ...base, animation: false, color: CHART_COLORS,
    grid: base.grid ? { left: 56, right: drawn.shape === 'matrix' && drawn.kind === 'heatmap' ? 62 : 48, top: base.legend ? 44 : 38, bottom: 36, containLabel: true } : base.grid,
    legend, visualMap,
    tooltip: { ...tooltip, backgroundColor: 'rgba(31,78,121,.94)', borderColor: 'transparent', borderWidth: 0,
      padding: [6, 8], textStyle: { color: '#fff', fontSize: 12 },
      formatter: (params: unknown) => {
        const list = (Array.isArray(params) ? params : [params]) as Record<string, unknown>[]
        const heading = list[0]?.axisValueLabel ?? list[0]?.axisValue
        return [heading === undefined ? '' : escape(heading), ...list.flatMap((one) => {
          const seriesAt = Number(one.seriesIndex ?? 0)
          if (drawn.shape === 'waterfall' && seriesAt === 0) return []
          let name = String(one.seriesName || one.name || '')
          let raw = one.value
          if (drawn.shape === 'waterfall') raw = drawn.values[Number(one.dataIndex ?? 0)]
          if (drawn.shape === 'matrix' && drawn.kind === 'heatmap' && Array.isArray(raw)) {
            name = `${drawn.rows[Number(raw[1])] ?? ''} / ${drawn.columns[Number(raw[0])] ?? ''}`
            raw = raw[2]
          }
          if (drawn.shape === 'matrix' && drawn.kind === 'sankey' && one.data && typeof one.data === 'object') {
            const link = one.data as { source?: string; target?: string }
            if (link.source && link.target) name = `${link.source} → ${link.target}`
            else if (raw === undefined) return [escape(name)]
          }
          if (drawn.shape === 'slice' || drawn.shape === 'funnel') name = String(one.name ?? name)
          const metricAt = drawn.shape === 'cartesian' ? seriesAt : 0
          const tone = Array.isArray(raw) ? undefined : numberTone(raw, formats.length === 1 ? formats[0] : formats[metricAt])
          const value = Array.isArray(raw) ? raw.map((v, at) => display(v, drawn.shape === 'radar' ? Number(one.dataIndex ?? 0) : at)).join(' / ') : display(raw, metricAt)
          const text = escape(value)
          return [`${escape(name)}: ${tone ? `<span style="color:${tone === 'good' ? '#4C9A5A' : '#D35454'}">${text}</span>` : text}`]
        })].filter(Boolean).join('<br>')
      },
    },
    xAxis: axis(base.xAxis, true) as EChartsOption['xAxis'],
    yAxis: axis(base.yAxis, false) as EChartsOption['yAxis'],
    series: series as EChartsOption['series'],
  }
}
