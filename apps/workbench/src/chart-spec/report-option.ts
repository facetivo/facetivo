import type { EChartsOption } from 'echarts'
import {
  metricUnit, numeric, REGION_COLORS, REGION_ORDER, REPORT_COLORS, reportFigure, reportStatus,
  type PanelReport, type ReportMetric, type ReportValue,
} from '@console/lib/report'
import type { ChartPanel } from './spec'
import type { Drawn } from './option'
import { productName, type ReportData } from './report-data'
import { dashboardFigure as figure } from './format'
import type { PanelFormat } from './spec'

interface Series {
  key: string
  name: string
  type: 'bar' | 'line'
  axis: number
  metric: ReportMetric
  color: string
  values: ReportValue[]
}

function escape(value: string): string {
  return value.replace(/[&<>"']/g, (char) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char]!)
}
function short(value: string, length: number) {
  return value.length > length ? `${value.slice(0, length)}…` : value
}
function axisFor(metric: ReportMetric, report: PanelReport, units: string[]): number {
  const unit = metricUnit(metric)
  let axis = metric.axis === 'right' ? 1 : metric.axis === 'left' ? 0
    : report.preset === 'ctrCvr' ? metric.kind === 'cvr' ? 1 : 0 : units.indexOf(unit)
  if (axis < 0) axis = units.length
  units[axis] = unit
  return axis
}
function paramsList(value: unknown): Record<string, unknown>[] {
  return (Array.isArray(value) ? value : [value]) as Record<string, unknown>[]
}
const tooltipStyle = {
  backgroundColor: 'rgba(31,78,121,.94)', borderColor: 'transparent', borderWidth: 0,
  padding: [6, 8], textStyle: { color: '#fff', fontSize: 12 },
}

/** The visual and plain-number rules apply to every chart, even without metric metadata. */
export function standardChartOption(base: EChartsOption, drawn: Drawn, format?: PanelFormat, locale = 'en'): EChartsOption {
  const display = (value: unknown) => format ? figure(value, format, locale) : reportFigure(value)
  const axis = (raw: EChartsOption['xAxis'] | EChartsOption['yAxis'], vertical: boolean) => {
    if (!raw) return raw
    const items = (Array.isArray(raw) ? raw : [raw]) as Record<string, unknown>[]
    const updated = items.map((one) => ({
      ...one,
      axisLine: { ...(one.axisLine as Record<string, unknown> ?? {}), lineStyle: { color: '#D8E0E9' } }, axisTick: { show: false },
      axisLabel: { ...(one.axisLabel as Record<string, unknown> ?? {}), color: '#43536A', fontSize: 11.5, margin: 10,
        ...(one.type === 'value' ? { formatter: display } : {}) },
      splitLine: { show: vertical && one.type === 'value', lineStyle: { color: '#EEF2F7' } },
    }))
    return (Array.isArray(raw) ? updated : updated[0]) as typeof raw
  }
  const original = (Array.isArray(base.series) ? base.series : base.series ? [base.series] : []) as Record<string, unknown>[]
  const series = original.map((one, at) => {
    const type = one.type
    const color = REPORT_COLORS[drawn.shape === 'waterfall' ? 0 : at % REPORT_COLORS.length]
    const guide = one.silent === true && drawn.shape === 'waterfall'
    return {
      ...one,
      ...(one.color !== undefined ? { color: REPORT_COLORS } : {}),
      ...(type === 'scatter' || type === 'gauge' ? { itemStyle: { ...(one.itemStyle as Record<string, unknown> ?? {}), color } } : {}),
      ...(type === 'gauge' ? { detail: { ...(one.detail as Record<string, unknown> ?? {}), formatter: display } } : {}),
      ...(type === 'bar' && !guide ? { itemStyle: { ...(one.itemStyle as Record<string, unknown> ?? {}), color, borderRadius: [3, 3, 0, 0] },
        barMaxWidth: 36 } : {}),
      ...(type === 'line' ? { itemStyle: { ...(one.itemStyle as Record<string, unknown> ?? {}), color },
        lineStyle: { ...(one.lineStyle as Record<string, unknown> ?? {}), color, width: 2.5 },
        smooth: 0.3, symbol: 'circle', symbolSize: 7 } : {}),
      ...(['bar', 'line', 'scatter', 'funnel'].includes(String(type)) ? {
        label: { ...(one.label as Record<string, unknown> ?? {}), show: !guide && type !== 'scatter', color, fontSize: 11.5,
          formatter: (params: { value: unknown; name?: string; dataIndex: number }) => {
            const raw = drawn.shape === 'waterfall' ? drawn.values[params.dataIndex]
              : Array.isArray(params.value) ? params.value[params.value.length - 1] : params.value
            if (numeric(raw) === null || numeric(raw) === 0) return ''
            return type === 'funnel' ? `${params.name ?? ''}: ${display(raw)}` : display(raw)
          } }, labelLayout: { hideOverlap: true },
      } : {}),
    }
  })
  const legend = base.legend && !Array.isArray(base.legend) ? {
    ...base.legend, top: 0, icon: 'roundRect', itemWidth: 12, itemHeight: 8, itemGap: 20,
    textStyle: { color: '#43536A', fontSize: 12 },
  } : base.legend
  const tooltip = base.tooltip && !Array.isArray(base.tooltip) ? base.tooltip : {}
  return {
    ...base, animation: false, color: REPORT_COLORS,
    grid: base.grid ? { left: 56, right: drawn.shape === 'matrix' && drawn.kind === 'heatmap' ? 62 : 48,
      top: base.legend ? 44 : 38, bottom: 36, containLabel: true } : base.grid,
    legend,
    tooltip: { ...tooltip, ...tooltipStyle,
      formatter: (params: unknown) => {
        const list = paramsList(params)
        const heading = list[0]?.axisValueLabel ?? list[0]?.axisValue
        return [heading === undefined ? '' : escape(String(heading)), ...list.flatMap((one) => {
          if (drawn.shape === 'waterfall' && Number(one.seriesIndex) === 0) return []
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
          const value = Array.isArray(raw) ? raw.map(display).join(' / ') : display(raw)
          const percent = drawn.shape === 'slice' && numeric(one.percent) !== null ? ` (${one.percent}%)` : ''
          return [`${escape(name)}: ${escape(value)}${percent}`]
        })].filter(Boolean).join('<br>')
      },
    },
    xAxis: axis(base.xAxis, false) as EChartsOption['xAxis'],
    yAxis: axis(base.yAxis, true) as EChartsOption['yAxis'],
    series: series as EChartsOption['series'],
  }
}

export function reportChartOption(
  drawn: Drawn, panel: ChartPanel, data: ReportData, headers: string[], locale: string, base: EChartsOption,
): EChartsOption {
  const report = panel.report!
  if (drawn.shape !== 'cartesian' && report.preset !== 'attainment') {
    return finishOther(base, drawn, panel, report, locale, data)
  }
  if (report.preset === 'attainment') return attainment(panel, data, headers, locale)
  const cartesian = drawn as Extract<Drawn, { shape: 'cartesian' }>
  const keys = panel.viz.series?.map((one) => one.key) ?? [panel.viz.y!]
  const xAt = data.answer.columns.indexOf(panel.viz.x ?? '')
  const splitAt = data.answer.columns.indexOf(panel.viz.split ?? '')
  const labelOf = (index: number) => String(data.answer.rows[index][xAt] ?? '-')
  let labels = cartesian.labels
  const groups = panel.viz.split ? [...new Set(data.answer.rows.filter((_, at) => !data.totalIndexes.has(at)).map((row) => String(row[splitAt])))] : []
  const order = report.preset === 'regions' ? REGION_ORDER : report.seriesOrder ?? []
  let names = panel.viz.split ? groups : keys
  names = [...names].sort((a, b) => {
    const ai = order.indexOf(a), bi = order.indexOf(b)
    return (ai < 0 ? order.length : ai) - (bi < 0 ? order.length : bi)
  })
  labels = [...new Set(data.answer.rows.flatMap((_, at) => data.totalIndexes.has(at) ? [] : [labelOf(at)]))]
  const product = report.preset === 'products' || report.preset === 'productRoas'
  const productLabel = (value: string) => {
    if (!report.product) return value
    const row = data.records.find((row) => String(row[report.product!.idField]) === value)
    return row ? productName(row, report) : value
  }
  const units: string[] = []
  const series: Series[] = names.map((name, index) => {
    const key = panel.viz.split ? keys[0] : name
    const metric = report.metrics[key] ?? { kind: 'number' as const }
    const axis = axisFor(metric, report, units)
    const original = panel.viz.series?.find((one) => one.key === key)
    const header = headers[data.answer.columns.indexOf(key)] ?? key
    const color = metric.color ?? (report.preset === 'regions' ? REGION_COLORS[REGION_ORDER.indexOf(name)] : undefined)
      ?? (panel.viz.split || product ? REPORT_COLORS[index % REPORT_COLORS.length]
        : metric.kind === 'spend' || metric.kind === 'ctr' || metric.stage === 'D1' ? REPORT_COLORS[0]
        : metric.kind === 'cvr' || metric.stage === 'D3' ? REPORT_COLORS[2]
        : metric.stage === 'D7' ? REPORT_COLORS[1]
        : metric.stage === 'D0' ? REPORT_COLORS[3]
        : REPORT_COLORS[index % REPORT_COLORS.length])
    return {
      key, name: panel.viz.split ? productLabel(name) : header,
      type: ['roas', 'productRoas', 'retention', 'ctrCvr'].includes(report.preset)
        ? metric.kind === 'spend' ? 'bar' : 'line'
        : report.preset === 'dailySpend' ? metric.kind === 'cpi' ? 'line' : 'bar'
        : ['regions', 'products'].includes(report.preset) ? 'bar'
        : original?.type ?? (panel.viz.kind === 'line' || panel.viz.kind === 'area' ? 'line' : 'bar'),
      axis, metric, color,
      values: labels.map((label) => {
        const at = data.answer.rows.findIndex((row, at) => !data.totalIndexes.has(at) && String(row[xAt] ?? '-') === label && (!panel.viz.split || String(row[splitAt]) === name))
        return data.values[at]?.[key] ?? { value: numeric(data.answer.rows[at]?.[data.answer.columns.indexOf(key)]), status: 'ready' }
      }),
    }
  })
  const linesOnly = series.every((one) => one.type === 'line')
  const right = series.some((one) => one.axis === 1)
  const stacked = report.preset === 'regions' || report.preset === 'products' || panel.viz.stack === 'stacked'
  const targetNames = (report.references ?? []).map((one) => one.label)
  const rule = (axis: number) => {
    const one = series.find((one) => one.axis === axis) ?? series[0]
    const max = Math.max(0, ...series.filter((one) => one.axis === axis).flatMap((one) => one.values.map((value) => value.value ?? 0)))
    return {
      type: 'value' as const,
      min: series.filter((one) => one.axis === axis).some((one) => one.values.some((value) => value.value !== null && value.value < 0)) ? undefined : 0,
      max: report.preset === 'retention' ? 100 : one.metric.kind === 'roas' ? Math.max(120, Math.ceil(max * 1.2), ...(report.references ?? []).filter((ref) => series.some((item) => item.axis === axis && item.key === ref.series)).map((ref) => ref.value * 1.1)) : undefined,
      axisLine: { show: false }, axisTick: { show: false },
      axisLabel: { color: '#43536A', fontSize: 11.5, margin: 10, formatter: (value: number) => reportFigure(value, one.metric, 'axis') },
      splitLine: { show: axis === 0, lineStyle: { color: '#EEF2F7' } },
    }
  }
  const output: Record<string, unknown>[] = series.flatMap((one) => {
    const line = one.type === 'line'
    const immature = one.values.some((value) => value.status === 'immature')
    const references = (report.references ?? []).filter((ref) => ref.series === one.key)
    const referenceColor = (ref: NonNullable<PanelReport['references']>[number]) => ref.color ?? (ref.kind === 'target' ? '#C0392B' : one.metric.stage === 'D7' ? '#C99B6A' : '#8FA6BC')
    const definition: Record<string, unknown> = {
      name: one.name, type: one.type, yAxisIndex: one.axis,
      data: one.values.map((value) => line && immature && value.status === 'immature' ? null : value.value),
      connectNulls: false,
      barWidth: report.preset === 'dailySpend' ? '36%' : stacked ? '40%' : undefined,
      ...(stacked && !line ? { stack: `report-${one.axis}` } : {}),
      itemStyle: { color: one.color, borderRadius: line ? undefined : [3, 3, 0, 0] },
      symbol: 'circle', symbolSize: 7, smooth: 0.3,
      lineStyle: { color: one.color, width: line ? 2.5 : undefined },
      labelLayout: { hideOverlap: true },
      label: {
        show: true,
        position: stacked && !line ? 'inside' : one.metric.labelPosition ?? (one.metric.stage === 'D7' && one.metric.kind === 'roas' ? 'bottom' : 'top'),
        color: stacked && !line ? '#fff' : one.color,
        fontSize: stacked && !line ? 10 : 11.5,
        formatter: (params: { dataIndex: number }) => {
          const value = one.values[params.dataIndex]
          if (!value || value.value === null || value.value === 0 || value.status !== 'ready') return ''
          if (report.preset === 'regions') {
            const total = series.filter((item) => item.type === 'bar' && item.axis === one.axis).reduce((sum, item) => sum + (item.values[params.dataIndex]?.value ?? 0), 0)
            if (total <= 0 || value.value < 25 || value.value / total < 0.08) return ''
            return `${reportFigure(value.value, one.metric, 'label')}(${(value.value / total * 100).toFixed(0)}%)`
          }
          return reportFigure(value.value, one.metric, 'label')
        },
      },
      ...(references.length ? { markLine: {
        symbol: 'none', silent: true,
        data: references.map((ref) => ({
          name: ref.label, yAxis: ref.value,
          lineStyle: { type: 'dashed', width: ref.kind === 'target' ? 1.4 : 1.5, color: referenceColor(ref) },
          label: { show: true, position: 'insideEndTop', formatter: `${ref.label} ${reportFigure(ref.value, one.metric)}`, color: referenceColor(ref) },
        })),
      } } : {}),
    }
    if (!line || !immature) return [definition]
    const dashed = one.values.map((value, at) => {
      const adjacent = one.values[at - 1]?.status === 'immature' || one.values[at + 1]?.status === 'immature'
      return value.status === 'immature' || adjacent ? value.value : null
    })
    return [definition, {
      name: one.name, type: 'line', yAxisIndex: one.axis, data: dashed,
      connectNulls: false, symbol: 'circle', symbolSize: 7, smooth: 0.3,
      itemStyle: { color: one.color }, lineStyle: { color: one.color, width: 2.5, type: 'dashed' },
      label: { show: true, position: one.metric.labelPosition ?? 'bottom', color: one.color, fontSize: 11.5,
        formatter: (params: { dataIndex: number }) => {
          const value = one.values[params.dataIndex]
          return value.status === 'immature' && value.value !== null && value.value !== 0 ? `${reportFigure(value.value, one.metric, 'label')}*` : ''
        },
      }, labelLayout: { hideOverlap: true },
    }]
  })
  if (stacked) {
    for (const axis of [...new Set(series.filter((one) => one.type === 'bar').map((one) => one.axis))]) {
      const bars = series.filter((one) => one.type === 'bar' && one.axis === axis)
      const metric = bars[0].metric
      output.push({
        name: locale === 'zh' ? '合计' : 'Total', type: 'scatter', symbolSize: 1, yAxisIndex: axis,
        itemStyle: { color: 'transparent' }, tooltip: { show: false },
        data: labels.map((_, at) => {
          const values = bars.map((one) => one.values[at].value)
          return values.some((one) => one === null) ? null : values.reduce<number>((sum, value) => sum + value!, 0)
        }),
        label: { show: true, position: 'top', color: '#2E5F8A', fontWeight: 700, fontSize: 11.5,
          formatter: (params: { value: unknown }) => numeric(params.value) ? reportFigure(params.value, metric, 'label') : '',
        }, labelLayout: { hideOverlap: true },
      })
    }
  }
  for (const ref of report.references ?? []) output.push({
    name: ref.label, type: 'line', data: [], symbol: 'none',
    lineStyle: { type: 'dashed', color: ref.color ?? (ref.kind === 'target' ? '#C0392B' : report.metrics[ref.series].stage === 'D7' ? '#C99B6A' : '#8FA6BC') },
  })
  return {
    animation: false, color: REPORT_COLORS,
    grid: { left: 56, right: right ? 66 : 32, top: 44, bottom: 36, containLabel: true },
    legend: {
      type: product ? 'scroll' : 'plain', top: 0,
      icon: 'roundRect', itemWidth: 12, itemHeight: 8, itemGap: product ? 16 : 20,
      textStyle: { color: '#43536A', fontSize: 12 },
      data: [...series.map((one) => one.name), ...targetNames],
      formatter: (name: string) => product ? short(name, 18) : name,
      tooltip: { show: true, ...tooltipStyle },
    },
    tooltip: { trigger: 'axis', axisPointer: { type: linesOnly ? 'line' : 'shadow' }, ...tooltipStyle,
      formatter: (params: unknown) => {
        const list = paramsList(params)
        const at = Number(list[0]?.dataIndex ?? 0)
        const title = escape(labels[at] ?? '')
        return [title, ...series.map((one) => {
          const value = one.values[at]
          const badge = reportStatus(value, locale, one.metric.maturity?.days)
          return `${escape(one.name)}: ${escape(reportFigure(value.value, one.metric))}${badge ? ` (${escape(badge)})` : ''}`
        })].join('<br>')
      },
    },
    xAxis: { type: 'category', data: labels, boundaryGap: !linesOnly,
      axisTick: { show: false }, axisLine: { lineStyle: { color: '#D8E0E9' } }, splitLine: { show: false },
      axisLabel: { fontSize: 11.5, color: '#43536A', margin: 10, hideOverlap: true, formatter: (name: string) => product ? short(productLabel(name), 18) : name },
    },
    yAxis: right ? [rule(0), rule(1)] : rule(0),
    series: output as EChartsOption['series'],
    aria: { enabled: true, description: `${panel.viz.kind}, ${labels.length} rows` },
  }
}

export function attainmentRows(panel: ChartPanel, data: ReportData) {
  const { actual, target } = panel.report!.attainment!
  return data.records.flatMap((_, at) => {
    if (data.totalIndexes.has(at)) return []
    const real = data.values[at][actual]
    const goal = data.values[at][target]
    const xAt = data.answer.columns.indexOf(panel.viz.x ?? '')
    const achieved = real.status === 'ready' && goal.status === 'ready' && real.value !== null && goal.value !== null && goal.value > 0 ? real.value / goal.value * 100 : null
    return [{ name: String(data.answer.rows[at][xAt] ?? '-'), real, goal, achieved }]
  })
}

function attainment(panel: ChartPanel, data: ReportData, headers: string[], locale: string): EChartsOption {
  const report = panel.report!
  const { actual, target } = report.attainment!
  const rows = attainmentRows(panel, data)
  const names = [headers[data.answer.columns.indexOf(actual)] ?? actual, headers[data.answer.columns.indexOf(target)] ?? target]
  return {
    animation: false, grid: { left: 56, right: 66, top: 44, bottom: 36, containLabel: true },
    legend: { top: 0, icon: 'roundRect', itemWidth: 12, itemHeight: 8, itemGap: 20, textStyle: { color: '#43536A', fontSize: 12 }, data: names },
    tooltip: { trigger: 'axis', ...tooltipStyle,
      formatter: (params: unknown) => {
        const row = rows[Number(paramsList(params)[0]?.dataIndex ?? 0)]
        return `${escape(row.name)}<br>${escape(names[0])}: ${escape(reportFigure(row.real.value, report.metrics[actual]))}<br>${escape(names[1])}: ${escape(reportFigure(row.goal.value, report.metrics[target]))}<br>${locale === 'zh' ? '达成' : 'Attainment'}: ${reportFigure(row.achieved, { kind: 'roas' })}`
      },
    },
    xAxis: { type: 'value', min: 0, axisTick: { show: false }, axisLine: { lineStyle: { color: '#D8E0E9' } }, axisLabel: { color: '#43536A', fontSize: 11.5, margin: 10, formatter: (value: number) => `${value}%` }, splitLine: { show: false } },
    yAxis: { type: 'category', data: rows.map((one) => one.name), axisLabel: { color: '#43536A', fontSize: 11.5, margin: 10 }, axisTick: { show: false }, axisLine: { lineStyle: { color: '#D8E0E9' } } },
    series: [actual, target].map((key, index) => ({
      name: names[index], type: 'bar', barMaxWidth: 16,
      itemStyle: { color: index === 0 ? '#2E5F8A' : '#C9D8E6', borderRadius: [0, 3, 3, 0] },
      data: rows.map((row) => (index === 0 ? row.real : row.goal).value),
      label: { show: true, position: 'right', color: '#43536A', fontSize: 11.5,
        formatter: (params: { dataIndex: number; value: unknown }) => {
          const value = index === 0 ? rows[params.dataIndex].real : rows[params.dataIndex].goal
          return !numeric(params.value) ? '' : `${reportFigure(params.value, report.metrics[key])}${value.status === 'immature' ? '*' : ''}`
        },
      }, labelLayout: { hideOverlap: true },
    })),
  }
}

function finishOther(base: EChartsOption, drawn: Drawn, panel: ChartPanel, report: PanelReport, locale: string, data: ReportData): EChartsOption {
  const keys = panel.viz.series?.map((one) => one.key) ?? [panel.viz.y ?? Object.keys(report.metrics)[0]]
  const metric = report.metrics[keys[0]]
  const detail = data.records.map((_, at) => at).filter((at) => !data.totalIndexes.has(at))
  const status = (params: Record<string, unknown>, key: string) => {
    let at = detail[Number(params.dataIndex ?? 0)]
    if (drawn.shape === 'matrix' && Array.isArray(params.value)) {
      const row = drawn.rows[Number(params.value[1])], column = drawn.columns[Number(params.value[0])]
      at = detail.find((at) => String(data.records[at][panel.viz.x!]) === row && String(data.records[at][panel.viz.split!]) === column) ?? -1
    } else if (drawn.shape === 'slice' || drawn.shape === 'funnel') {
      at = detail.find((at) => String(data.records[at][panel.viz.x!]) === params.name) ?? -1
    }
    return data.values[at]?.[key]
  }
  const formatted = { ...base, animation: false, color: REPORT_COLORS,
    tooltip: { ...tooltipStyle, trigger: drawn.shape === 'points' || drawn.shape === 'slice' || drawn.shape === 'funnel' || drawn.shape === 'hierarchy' ? 'item' as const : 'axis' as const,
      formatter: (params: unknown) => paramsList(params).map((one) => {
        const raw = one.value
        if (Array.isArray(raw)) {
          const values = drawn.shape === 'matrix' ? [raw[2]] : drawn.shape === 'boxes' ? raw.slice(-5) : raw
          const key = drawn.shape === 'radar' ? keys[Number(one.dataIndex ?? 0)] : keys[Number(one.seriesIndex ?? 0)]
          const badge = reportStatus(status(one, key) ?? { value: null, status: 'ready' }, locale, report.metrics[key]?.maturity?.days)
          return `${escape(String(one.name ?? one.seriesName ?? ''))}: ${values.map((value, at) => escape(reportFigure(value, drawn.shape === 'points' ? report.metrics[keys[at]] : report.metrics[key] ?? metric))).join(' / ')}${badge ? ` (${escape(badge)})` : ''}`
        }
        const key = keys[Number(one.seriesIndex ?? 0)]
        const badge = reportStatus(status(one, key) ?? { value: null, status: 'ready' }, locale, report.metrics[key]?.maturity?.days)
        return `${escape(String(one.name ?? one.seriesName ?? ''))}: ${escape(reportFigure(raw, report.metrics[key] ?? metric))}${badge ? ` (${escape(badge)})` : ''}`
      }).join('<br>'),
    },
  }
  const axis = (raw: unknown, horizontal: boolean) => {
    if (!raw) return undefined
    const items = (Array.isArray(raw) ? raw : [raw]) as Record<string, unknown>[]
    const updated = items.map((one, at) => ({
      ...one,
      axisTick: { show: false },
      axisLabel: { color: '#43536A', fontSize: 11.5, margin: 10,
        ...(one.type === 'value' ? { formatter: (value: number) => reportFigure(value, drawn.shape === 'points' ? report.metrics[keys[horizontal ? 0 : 1]] : report.metrics[keys[at]] ?? metric, 'axis') } : {}),
      },
      splitLine: { show: !horizontal, lineStyle: { color: '#D8E0E9' } },
    }))
    return Array.isArray(raw) ? updated : updated[0]
  }
  const source = (Array.isArray(base.series) ? base.series : base.series ? [base.series] : []) as Record<string, unknown>[]
  const series = source.map((one, at) => ({
    ...one,
    ...(drawn.shape === 'gauge' ? { detail: { formatter: (value: number) => `${reportFigure(value, metric)}${status({ dataIndex: 0 }, keys[0])?.status === 'immature' ? '*' : ''}` } } : {}),
    ...(['slice', 'funnel', 'points', 'waterfall'].includes(drawn.shape) ? { label: {
      show: drawn.shape !== 'points', position: drawn.shape === 'slice' ? 'outside' : 'top',
      formatter: (params: { value: unknown; name: string; dataIndex: number }) => {
        if (!numeric(params.value)) return ''
        const key = keys[at] ?? keys[0]
        const value = `${reportFigure(params.value, report.metrics[key] ?? metric, 'label')}${status(params, key)?.status === 'immature' ? '*' : ''}`
        return drawn.shape === 'slice' || drawn.shape === 'funnel' ? `${params.name}: ${value}` : value
      },
    }, labelLayout: { hideOverlap: true } } : {}),
  }))
  void locale
  return { ...formatted, grid: { left: 56, right: 32, top: 44, bottom: 36, containLabel: true }, xAxis: axis(base.xAxis, true) as EChartsOption['xAxis'], yAxis: axis(base.yAxis, false) as EChartsOption['yAxis'], series: series as EChartsOption['series'] }
}

export function reportChartProblems(panel: ChartPanel, data?: ReportData): string[] {
  const report = panel.report!
  const keys = panel.viz.series?.map((one) => one.key) ?? (panel.viz.y ? [panel.viz.y] : [])
  const problems: string[] = []
  const axes = new Map<number, string>()
  const units: string[] = []
  for (const key of keys) {
    const metric = report.metrics[key]
    if (!metric) { problems.push(`${key}: configure a report metric`); continue }
    const unit = metricUnit(metric)
    const axis = axisFor(metric, report, units)
    if (axis > 1) problems.push('a chart supports at most two different units; split this panel')
    if (axes.has(axis) && axes.get(axis) !== unit) problems.push(`${key}: incompatible units on the same axis`)
    axes.set(axis, unit)
  }
  if (data && panel.viz.x && ['bar', 'line', 'area'].includes(panel.viz.kind)) {
    const seen = new Set<string>()
    const x = data.answer.columns.indexOf(panel.viz.x)
    const split = data.answer.columns.indexOf(panel.viz.split ?? '')
    data.answer.rows.forEach((row, at) => {
      if (data.totalIndexes.has(at)) return
      const key = JSON.stringify([row[x], split >= 0 ? row[split] : null])
      if (seen.has(key)) problems.push('duplicate category/group: aggregate the query at the chart grain')
      seen.add(key)
      if (report.preset === 'regions' && split >= 0 && !REGION_ORDER.includes(String(row[split]))) problems.push('region values must use 欧美, 东南亚, 拉美, 中东, 其他')
    })
  }
  if (panel.viz.split && keys.length > 1 && panel.viz.kind !== 'pivot') problems.push('split charts draw one metric; split the panel or remove the group dimension')
  if (panel.viz.stack === 'percent') problems.push('report stacked charts use absolute values; disable percentage stacking')
  if (['dailySpend', 'roas', 'regions', 'ctrCvr', 'products', 'productRoas', 'retention'].includes(report.preset) && !['line', 'bar', 'area'].includes(panel.viz.kind)) problems.push(`${report.preset}: use a bar or line chart`)
  return problems
}
