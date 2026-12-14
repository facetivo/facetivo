import type { EChartsOption } from 'echarts'
import type { SunburstSeriesOption } from 'echarts/charts'
import type { PanelTone } from '@console/types'
import { axisText, figure, tick } from '../model/format'
import type { PanelFormat } from '../model/spec'

/** One drawn key, as far as the drawing is concerned: a name, a shape, a side and its numbers. */
export interface DrawnSeries {
  name: string
  prior?: { index: number; kind: 'yoy' | 'previous' }
  type: 'bar' | 'line'
  axis: 'left' | 'right'
  /** Split series of the same measure stack together. */
  stackGroup?: string
  /** The legend selects this split value across all measures and axes. */
  dimensionValue?: string
  /** On a multi-measure split, the measure's name without the dimension value. */
  measureLabel?: string
  /** A gap is a row the answer had no number for; it is drawn as a gap, not as a zero. */
  values: (number | null)[]
  /** How this series' numbers are written where they are read whole: the tooltip. */
  format?: PanelFormat
  /** Per point, the change against each earlier period, already written down. */
  changes?: string[][]
}

/** A line across the plot, resolved to a number before it reaches the drawing. */
export interface DrawnReference {
  value: number
  label: string
  axis: 'left' | 'right'
  tone: PanelTone
  /** An average is drawn dotted, a target dashed: two lines that mean different things look it. */
  kind: 'const' | 'avg'
}

// Colours are read off the page rather than written down here. The theme is a set of custom
// properties on <html>, so a chart that copied its colours would be the one thing still in the
// old theme after a switch.
export interface Palette {
  /** The line, and the bars, when there is only one. */
  stroke: string
  /** Axis labels and the numbers on them. */
  text: string
  /** The axis itself and the rules across the plot. */
  line: string
  /** The tooltip's own surface: it sits on top of the page and has to carry its own contrast. */
  surface: string
  ink: string
  /** One hue per drawn key, in the order they are read. */
  hues: string[]
  /** A colour per meaning, for what is drawn because of what it means rather than which key it is. */
  tones: Record<PanelTone, string>
}

const VARS = {
  stroke: '--chart-stroke',
  text: '--text-tertiary',
  line: '--border-medium',
  surface: '--surface-popover',
  ink: '--text-primary',
} as const

const HUE_VARS = ['--chart-series-1', '--chart-series-2', '--chart-series-3', '--chart-series-4']

const TONES: PanelTone[] = ['accent', 'success', 'warning', 'danger', 'muted']

const FALLBACK: Palette = {
  stroke: 'rgb(37, 99, 235)',
  text: 'rgb(107, 114, 128)',
  line: 'rgb(209, 213, 219)',
  surface: 'rgb(255, 255, 255)',
  ink: 'rgb(31, 41, 55)',
  hues: ['rgb(37, 99, 235)', 'rgb(4, 120, 87)', 'rgb(180, 83, 9)', 'rgb(220, 38, 38)'],
  tones: {
    accent: 'rgb(37, 99, 235)',
    success: 'rgb(22, 163, 74)',
    warning: 'rgb(217, 119, 6)',
    danger: 'rgb(220, 38, 38)',
    muted: 'rgb(107, 114, 128)',
  },
}

// A custom property is read at its computed value, so `var(--blue-600)` arrives as "37 99 235" —
// three numbers, which is the one shape canvas can be handed without a CSS parser in between.
//
// It is read off the element the chart is drawn in, not off the page: a board that names its own
// palette sets the series colours on itself, and a chart reading <html> would never see them.
export function chartPalette(from?: Element | null): Palette {
  const style = getComputedStyle(from ?? document.documentElement)
  const read = (name: string, fallback: string) => {
    const raw = style.getPropertyValue(name).trim()
    return raw ? `rgb(${raw.split(/\s+/).join(', ')})` : fallback
  }
  return {
    stroke: read(VARS.stroke, FALLBACK.stroke),
    text: read(VARS.text, FALLBACK.text),
    line: read(VARS.line, FALLBACK.line),
    surface: read(VARS.surface, FALLBACK.surface),
    ink: read(VARS.ink, FALLBACK.ink),
    hues: HUE_VARS.map((name, at) => read(name, FALLBACK.hues[at])),
    tones: Object.fromEntries(
      TONES.map((tone) => [tone, read(`--wb-tone-${tone}`, FALLBACK.tones[tone])]),
    ) as Palette['tones'],
  }
}

/** The tooltip line for one point: the series, its whole number, and how it compares. */
function tooltipLine(
  marker: string,
  name: string,
  value: unknown,
  format: PanelFormat | undefined,
  changes: string[] | undefined,
  locale: string,
  share?: string,
) {
  const written = value === null || value === undefined ? '—' : figure(value, format, locale)
  const compared = changes && changes.length > 0 ? ` <span style="opacity:.75">${changes.map(escapeHtml).join(' · ')}</span>` : ''
  return `${marker}${escapeHtml(name)} <b>${escapeHtml(share ?? written)}</b>${share ? ` (${escapeHtml(written)})` : ''}${compared}`
}

function escapeHtml(text: string): string {
  return text.replace(/[&<>"']/g, (one) => `&#${one.charCodeAt(0)};`)
}

/** Black or white, whichever survives the colour it is written on. */
function inkOn(color: string): string {
  const parts = color.match(/\d+(?:\.\d+)?/g)
  if (!parts || parts.length < 3) return '#ffffff'
  const [r, g, b] = parts.slice(0, 3).map(Number)
  const luminance = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255
  return luminance > 0.55 ? '#1f2937' : '#ffffff'
}

function cartesianOption(
  drawn: Extract<Drawn, { shape: 'cartesian' }>,
  palette: Palette,
  hidden: ReadonlySet<string>,
  hiddenMeasures: ReadonlySet<string>,
): EChartsOption {
  const { series: source, stack, area, references, locale = 'en', showValues = false } = drawn
  const dimensions = new Map(chartLegend(drawn).map((value, index) => [value, index]))
  // Keep bars, earlier periods and tooltip deltas on the same original rows. Colours
  // come from the full answer so removing the first category cannot recolour the rest.
  const rows = drawn.categoryLegend && hidden.size
    ? drawn.labels.flatMap((label, row) => hidden.has(label) ? [] : [row])
    : undefined
  const labels = rows ? rows.map((row) => drawn.labels[row]) : drawn.labels
  const barColors = drawn.categoryLegend ? labels.map((label) => legendColor(palette, dimensions.get(label) ?? 0)) : undefined
  const measures = new Map(legendMeasures(drawn).map(({ key, style }) => [key, style]))
  const visible = source.flatMap((one, index) => {
    const value = one.dimensionValue
    if (value !== undefined && hidden.has(value)) return []
    if (hiddenMeasures.has(measureKey(one, index))) return []
    const { values, changes } = one
    return [{
      one: rows ? {
        ...one,
        values: rows.map((row) => values[row]),
        changes: changes && rows.map((row) => changes[row]),
      } : one,
      color: legendColor(palette, value === undefined ? index : dimensions.get(value) ?? index),
      measure: one.stackGroup === undefined ? undefined : measures.get(one.stackGroup),
    }]
  })
  const series = visible.map(({ one }) => one)
  const twoAxes = source.some((one) => one.axis === 'right')
  const onlyLines = source.every((one) => one.type === 'line')
  const percent = stack === 'percent'
  const stackKey = (one: DrawnSeries) => `${one.axis}:${one.stackGroup ?? ''}`
  const stacked = (one: DrawnSeries) => percent || stack === 'stacked' && (area || one.type === 'bar')
  const fitLineRange = onlyLines && !area && !percent
  const percentText = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 2 })

  const totals = new Map<string, number[]>()
  if (percent) {
    for (const one of series) {
      const key = stackKey(one)
      const magnitudes = totals.get(key) ?? labels.map(() => 0)
      // Use magnitude as the denominator so positive and negative shares cannot cancel each other.
      one.values.forEach((value, at) => { magnitudes[at] += Math.abs(value ?? 0) })
      totals.set(key, magnitudes)
    }
  }
  const plotted = series.map((one) => {
    const magnitudes = totals.get(stackKey(one))
    return magnitudes ? one.values.map((value, at) => value === null ? null : magnitudes[at] ? value / magnitudes[at] : 0) : one.values
  })
  const percentBounds = percent ? {
    min: series.some((one) => one.values.some((value) => (value ?? 0) < 0)) ? -1 : 0,
    max: series.some((one) => one.values.some((value) => (value ?? 0) > 0)) ? 1 : 0,
  } : undefined
  if (percentBounds && percentBounds.min === percentBounds.max) percentBounds.max = 1
  // Reference values and their labels are declared in the original unit.
  const referenceLines = percent ? [] : references ?? []
  // Each line goes on the first series read against its axis: a reference belongs to an axis, not
  // to a series, and drawing it once is what keeps a two-series chart from showing it twice.
  const referencesOn = (at: number) => {
    const side = series[at].axis
    if (series.findIndex((one) => one.axis === side) !== at) return []
    return referenceLines.filter((one) => one.axis === side)
  }
  const markLine = (at: number) => {
    const lines = referencesOn(at)
    if (lines.length === 0) return {}
    return {
      markLine: {
        silent: true,
        symbol: 'none',
        animation: false,
        data: lines.map((one) => ({
          yAxis: one.value,
          lineStyle: {
            color: palette.tones[one.tone],
            type: one.kind === 'avg' ? ('dotted' as const) : ('dashed' as const),
            width: 1.25,
          },
          // The label sits on its own chip of the page's surface: a line drawn through the top of a
          // bar would otherwise write its name in grey on the bar's own colour.
          label: {
            formatter: one.label,
            position: 'insideEndTop' as const,
            color: palette.tones[one.tone],
            fontSize: 10,
            backgroundColor: palette.surface,
            padding: [1, 4],
            borderRadius: 3,
          },
        })),
      },
    }
  }

  const valueAxis = (show: boolean, split: boolean, side: 'left' | 'right') => {
    // The axis is written in the unit of the numbers read against it, and stretches to take in any
    // line drawn across it: a target above every bar is still a target somebody has to see.
    const onSide = series.filter((one) => one.axis === side)
    const format = source.find((one) => one.axis === side)?.format
    const lines = referenceLines.filter((one) => one.axis === side).map((one) => one.value)
    const bounds: { min?: number; max?: number } = percentBounds ?? {}
    if (lines.length > 0) {
      let dataHigh = fitLineRange ? -Infinity : 0
      let dataLow = fitLineRange ? Infinity : 0
      for (const at of labels.keys()) {
        const stacks = new Map<string, { low: number; high: number }>()
        for (const one of onSide) {
          const value = one.values[at]
          if (value == null) continue
          if (stacked(one)) {
            const key = stackKey(one)
            const extent = stacks.get(key) ?? { low: 0, high: 0 }
            extent.low += Math.min(0, value)
            extent.high += Math.max(0, value)
            stacks.set(key, extent)
          } else {
            dataLow = Math.min(dataLow, value)
            dataHigh = Math.max(dataHigh, value)
          }
        }
        for (const extent of stacks.values()) {
          dataLow = Math.min(dataLow, extent.low)
          dataHigh = Math.max(dataHigh, extent.high)
        }
      }
      const highest = Math.max(...lines)
      const lowest = Math.min(...lines)
      if (highest > dataHigh) bounds.max = highest + Math.abs(highest) * 0.08
      if (lowest < dataLow) bounds.min = lowest - Math.abs(lowest) * 0.08
    }
    return {
      type: 'value' as const,
      show,
      // An unfilled line shows the shape of a change. Bars and areas encode magnitude from zero.
      scale: fitLineRange,
      ...bounds,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: {
        color: palette.text, fontSize: 11,
        formatter: (value: number) => percent ? percentText.format(value) : axisText(value, format, locale),
      },
      splitLine: { show: split, lineStyle: { color: palette.line, opacity: 0.6 } },
    }
  }

  return {
    // Nothing moves on its own: a chart in a conversation is read, quoted and compared, and one
    // that is still settling when it is looked at reads as if the number were uncertain.
    animation: false,
    // The canvas cannot carry padding (echarts sizes it from the element's client box, which
    // counts padding), so the inset from the card's edge is the grid's — and with `containLabel`
    // it is an inset around the labels rather than around the plot.
    grid: { left: 12, right: twoAxes ? 26 : 20, top: 10, bottom: 18, containLabel: true },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: onlyLines ? 'line' : 'shadow' },
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
      // The tooltip uses the panel's number format and includes the period comparisons.
      formatter: (raw: unknown) => {
        const items = (Array.isArray(raw) ? raw : [raw]) as {
          axisValueLabel?: string
          name?: string
          marker?: string
          seriesIndex?: number
          dataIndex?: number
          value?: unknown
        }[]
        if (items.length === 0) return ''
        const head = escapeHtml(items[0].axisValueLabel ?? items[0].name ?? '')
        const lines = items.map((item) => {
          const seriesIndex = item.seriesIndex ?? 0
          const dataIndex = item.dataIndex ?? 0
          const drawn = series[seriesIndex]
          const share = plotted[seriesIndex]?.[dataIndex]
          return tooltipLine(
            item.marker ?? '',
            drawn?.name ?? '',
            percent ? drawn?.values[dataIndex] : item.value,
            drawn?.format,
            drawn?.changes?.[dataIndex],
            locale,
            percent && share != null ? percentText.format(share) : undefined,
          )
        })
        return [head, ...lines].join('<br/>')
      },
    },
    xAxis: {
      type: 'category',
      data: labels,
      boundaryGap: !onlyLines,
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      // More points than fit is the ordinary case for a series; the ones that do not fit are
      // dropped rather than set on top of each other.
      axisLabel: { color: palette.text, fontSize: 11, hideOverlap: true },
    },
    yAxis: twoAxes
      ? [valueAxis(true, true, 'left'), valueAxis(true, false, 'right')]
      : valueAxis(true, true, 'left'),
    series: visible.map(({ one, color, measure }, at) => ({
      name: one.name,
      type: one.type,
      yAxisIndex: one.axis === 'right' ? 1 : 0,
      ...(stacked(one) ? { stack: stackKey(one), stackStrategy: 'samesign' as const } : {}),
      // A label inside a bar is written on the bar's own colour, so it takes the ink that survives
      // it; a label above the bar sits on the page and keeps the page's ink.
      data:
        (showValues || barColors) && one.type === 'bar'
          ? plotted[at].map((value, row) => ({
              value,
              itemStyle: barColors ? { color: barColors[row] } : undefined,
              label: showValues ? {
                // The label sits on the bar rather than above it: a row of labels over the bars
                // collides with the reference lines, and on a narrow card with its neighbours.
                position:
                  stack && stack !== 'grouped'
                    ? ('inside' as const)
                    : (value ?? 0) < 0
                      ? ('insideBottom' as const)
                      : ('insideTop' as const),
                color: inkOn(barColors?.[row] ?? color),
              } : undefined,
            }))
          : plotted[at],
      ...markLine(at),
      // A gap where the answer had no number, rather than a line drawn through it as if it had one.
      connectNulls: false,
      ...(one.type === 'line'
        ? {
            showSymbol: !one.prior && one.values.length <= 24,
            symbol: measure?.symbol,
            symbolSize: measure ? 5 : 4,
            lineStyle: { width: 1.5, color, type: one.prior ? (one.prior.kind === 'previous' ? 'dashed' as const : 'dotted' as const) : measure?.line,
              opacity: one.prior ? 0.78 : 1 },
            itemStyle: { color },
            ...(area && !one.prior ? { areaStyle: { color, opacity: 0.16 } } : {}),
          }
        : {
            // Spacing stated as the gap, not the bar: a card is a column wide now, and three bars
            // at a fixed 36px are three sticks with a field of white between them.
            barCategoryGap: '35%',
            itemStyle: {
              color, opacity: 0.85, borderRadius: [2, 2, 0, 0],
              ...(measure?.decal ? { decal: { ...measure.decal, color: `${inkOn(color)}a0` } } : {}),
            },
            ...(showValues
              ? {
                  label: {
                    show: true,
                    fontSize: 9,
                    formatter: (params: { value?: unknown }) => {
                      const value = (params as { value?: unknown }).value
                      if (value === null || value === undefined) return ''
                      // The bar is a dozen characters wide at most: the compact form fits inside it,
                      // and the tooltip still has the whole number.
                      return percent ? percentText.format(Number(value)) : axisText(Number(value), one.format, locale)
                    },
                  },
                  // More bars than the card is wide is the ordinary case; the label that would sit
                  // on another is dropped rather than drawn twice.
                  labelLayout: { hideOverlap: true },
                }
              : {}),
          }),
    })),
  }
}

// ── What a picture is made of, once the answer has been read ─────────────────────────────────
//
// Three shapes, because three kinds of picture: something over an axis, something cut into slices,
// and something nested by levels. The reader decides which; the drawing only lays it out.

export interface Slice {
  name: string
  value: number
}

export interface TreeNode {
  name: string
  value?: number
  children?: TreeNode[]
}

export type Drawn =
  | {
      shape: 'cartesian'
      labels: string[]
      /** Single-measure bars use the axis categories as their dimension legend. */
      categoryLegend?: boolean
      series: DrawnSeries[]
      stack?: 'grouped' | 'stacked' | 'percent'
      /** Lines with the space under them filled: an area chart is that and nothing else. */
      area?: boolean
      /** Lines across the plot: a target, an average. */
      references?: DrawnReference[]
      /** The reader's language, for every number written on the canvas. */
      locale?: string
      /** Write each bar's number on the bar. */
      showValues?: boolean
    }
  | { shape: 'slice'; slices: Slice[] }
  | { shape: 'funnel'; slices: Slice[] }
  | { shape: 'hierarchy'; nodes: TreeNode[] }
  /** Two dimensions and a number: a grid to shade, a table to pivot, or a flow to route. */
  | { shape: 'matrix'; rows: string[]; columns: string[]; cells: (number | null)[]; kind: 'heatmap' | 'sankey' }
  | { shape: 'radar'; indicators: string[]; series: { name: string; values: (number | null)[] }[] }
  /** The steps between one number and the next, plus the total they arrive at. */
  | { shape: 'waterfall'; labels: string[]; values: number[] }
  /** A pivot is drawn as a table, not as a canvas: it has no drawing of its own. */
  | {
      shape: 'grid'
      rows: string[]
      columns: string[]
      /** One band of columns per number, in the order the panel names them. */
      measures: string[]
      /** The answer's key of each number, for its format, its rule and its comparison. */
      keys: string[]
      /** Indexed row-major, then by measure: `(row * columns.length + column) * measures.length + m`. */
      cells: (number | null)[]
      /** For each cell, the answer row it came from: what its comparison is read off. */
      origin: (number | null)[]
    }
  /** The five numbers that make a box, one box per value of the axis. */
  | { shape: 'boxes'; name?: string; boxes: { name: string; stats: [number, number, number, number, number] }[] }
  /** One number against a ceiling. */
  | { shape: 'gauge'; value: number; max: number; name?: string }
  /** One point per row, read off two columns. */
  | { shape: 'points'; points: [number, number][]; x: string; y: string }
  /** How many rows fall in each slice of one column's range. */
  | {
      shape: 'histogram'
      bins: { from: number; to: number; count: number }[]
      name: string
      format?: PanelFormat
      locale?: string
    }
  /** One signed number per category, either side of zero. */
  | {
      shape: 'diverging'
      labels: string[]
      values: (number | null)[]
      name: string
      format?: PanelFormat
      locale?: string
    }

export function chartLegend(drawn: Drawn): string[] {
  if (drawn.shape === 'cartesian') {
    if (drawn.categoryLegend) return [...new Set(drawn.labels)]
    return [...new Set(drawn.series.flatMap((one) => one.dimensionValue === undefined ? [] : [one.dimensionValue]))]
  }
  if (drawn.shape === 'slice' || drawn.shape === 'funnel') return [...new Set(drawn.slices.map((one) => one.name))]
  if (drawn.shape === 'hierarchy') return drawn.nodes.map((one) => one.name)
  return []
}

interface MeasureStyle {
  pattern: 'solid' | 'diagonal' | 'dots' | 'stripes'
  line: 'solid' | 'dashed' | 'dotted' | number[]
  symbol: string
  decal?: { symbol?: string; dashArrayX: number[]; dashArrayY: number[]; rotation?: number }
}

const MEASURE_STYLES: MeasureStyle[] = [
  { pattern: 'solid', line: 'solid', symbol: 'circle' },
  { pattern: 'diagonal', line: 'dashed', symbol: 'diamond', decal: { dashArrayX: [1, 0], dashArrayY: [2, 4], rotation: Math.PI / 4 } },
  { pattern: 'dots', line: 'dotted', symbol: 'triangle', decal: { symbol: 'circle', dashArrayX: [2, 3], dashArrayY: [2, 3] } },
  { pattern: 'stripes', line: [6, 2, 1, 2], symbol: 'rect', decal: { dashArrayX: [1, 0], dashArrayY: [2, 4] } },
]

function measureKey(series: DrawnSeries, index: number) {
  if (series.dimensionValue !== undefined) return series.stackGroup ?? ''
  return JSON.stringify([series.name, index, series.prior?.kind])
}

export function legendMeasures(drawn: Drawn) {
  if (drawn.shape !== 'cartesian' || drawn.series.length < 2) return []
  if (drawn.series.every((one) => one.dimensionValue === undefined)) {
    return drawn.series.map((one, index) => ({
      key: measureKey(one, index), name: one.name, type: one.type,
      style: MEASURE_STYLES[one.prior ? one.prior.kind === 'previous' ? 1 : 2 : 0],
    }))
  }
  const measures = new Map<string, { name: string; type: DrawnSeries['type'] }>()
  for (const { stackGroup, measureLabel, type } of drawn.series) {
    if (stackGroup !== undefined && measureLabel !== undefined) measures.set(stackGroup, { name: measureLabel, type })
  }
  return [...measures].map(([key, measure], index) => ({
    key, ...measure, style: MEASURE_STYLES[index % MEASURE_STYLES.length],
  }))
}

function legendColor(palette: Palette, index: number): string {
  return palette.hues[index % palette.hues.length]
}

export function legendSwatch(index: number): string {
  return `rgb(var(${HUE_VARS[index % HUE_VARS.length]}))`
}

const noHiddenValues: ReadonlySet<string> = new Set()

/** One entry point: the drawing asks what it has been handed, not which kind asked for it. */
export function chartOption(drawn: Drawn, palette: Palette, hidden = noHiddenValues, hiddenMeasures = noHiddenValues): EChartsOption {
  if (drawn.shape === 'slice') return pieOption(visibleCategories(drawn.slices, palette, hidden), palette)
  if (drawn.shape === 'funnel') return funnelOption(visibleCategories(drawn.slices, palette, hidden), palette)
  if (drawn.shape === 'hierarchy') return sunburstOption(visibleCategories(drawn.nodes, palette, hidden), palette)
  if (drawn.shape === 'matrix') return matrixOption(drawn, palette)
  if (drawn.shape === 'radar') return radarOption(drawn, palette)
  if (drawn.shape === 'waterfall') return waterfallOption(drawn, palette)
  if (drawn.shape === 'boxes') return boxOption(drawn, palette)
  if (drawn.shape === 'gauge') return gaugeOption(drawn, palette)
  if (drawn.shape === 'points') return scatterOption(drawn, palette)
  if (drawn.shape === 'histogram') return histogramOption(drawn, palette)
  if (drawn.shape === 'diverging') return divergingOption(drawn, palette)
  // A grid is a table; the app draws it, not the canvas.
  if (drawn.shape === 'grid') return {}
  return cartesianOption(drawn, palette, hidden, hiddenMeasures)
}

type Colored<T> = T & { itemStyle: { color: string; opacity?: number } }

function visibleCategories<T extends Slice | TreeNode>(source: T[], palette: Palette, hidden: ReadonlySet<string>): Colored<T>[] {
  const colors = new Map([...new Set(source.map((one) => one.name))].map((name, index) => [name, legendColor(palette, index)]))
  return source.flatMap((one) => {
    const color = colors.get(one.name) ?? palette.stroke
    return hidden.has(one.name) ? [] : [{ ...one, itemStyle: { color } }]
  })
}

/**
 * Bins of equal width over one column's range. The last bin includes the largest value, so every
 * value lands somewhere and the counts add up to the rows that had a number.
 */
export function binsOf(values: number[], count: number): { from: number; to: number; count: number }[] {
  if (values.length === 0) return []
  const bins = Math.min(50, Math.max(1, Math.round(count)))
  const low = Math.min(...values)
  const high = Math.max(...values)
  if (low === high) return [{ from: low, to: high, count: values.length }]
  const width = (high - low) / bins
  const out = Array.from({ length: bins }, (_, at) => ({
    from: low + width * at,
    to: at === bins - 1 ? high : low + width * (at + 1),
    count: 0,
  }))
  for (const value of values) {
    const at = Math.min(bins - 1, Math.floor((value - low) / width))
    out[at].count += 1
  }
  return out
}

function histogramOption(
  drawn: { bins: { from: number; to: number; count: number }[]; name: string; format?: PanelFormat; locale?: string },
  palette: Palette,
): EChartsOption {
  const edge = (value: number) => axisText(value, drawn.format, drawn.locale)
  return {
    animation: false,
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
    },
    grid: { left: 12, right: 20, top: 12, bottom: 18, containLabel: true },
    xAxis: {
      type: 'category',
      data: drawn.bins.map((one) => `${edge(one.from)}–${edge(one.to)}`),
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, hideOverlap: true },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, formatter: (value: number) => tick(value) },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.6 } },
    },
    series: [
      {
        name: drawn.name,
        type: 'bar',
        // Bins touch: a histogram is a continuous range cut into pieces, not a row of categories.
        barCategoryGap: '4%',
        data: drawn.bins.map((one) => one.count),
        itemStyle: { color: palette.hues[0], opacity: 0.85, borderRadius: [2, 2, 0, 0] },
      },
    ],
  }
}

function divergingOption(
  drawn: { labels: string[]; values: (number | null)[]; name: string; format?: PanelFormat; locale?: string },
  palette: Palette,
): EChartsOption {
  const write = (value: unknown) => figure(value, drawn.format, drawn.locale)
  const largest = drawn.values.reduce<number>((high, one) => Math.max(high, Math.abs(one ?? 0)), 0)
  return {
    animation: false,
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
      valueFormatter: (value) => (value === null || value === undefined ? '—' : write(value)),
    },
    grid: { left: 12, right: 24, top: 10, bottom: 18, containLabel: true },
    // Zero is the middle: the same distance either way means the same size of change.
    xAxis: {
      type: 'value',
      min: -largest || -1,
      max: largest || 1,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: {
        color: palette.text,
        fontSize: 11,
        formatter: (value: number) => axisText(value, drawn.format, drawn.locale),
      },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.6 } },
    },
    yAxis: {
      type: 'category',
      data: drawn.labels,
      inverse: true,
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11 },
    },
    series: [
      {
        name: drawn.name,
        type: 'bar',
        barCategoryGap: '35%',
        data: drawn.values.map((value) => ({
          value,
          itemStyle: {
            color: (value ?? 0) < 0 ? palette.tones.danger : palette.tones.success,
            opacity: 0.85,
            borderRadius: 2,
          },
        })),
        label: {
          show: true,
          position: 'right',
          color: palette.text,
          fontSize: 10,
          formatter: (params) => {
            const value = Number((params as { value?: unknown }).value)
            if (!Number.isFinite(value)) return ''
            return `${value > 0 ? '+' : ''}${write(value)}`
          },
        },
      },
    ],
  }
}

function pieOption(slices: Colored<Slice>[], palette: Palette): EChartsOption {
  return {
    animation: false,
    tooltip: {
      trigger: 'item',
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
      formatter: '{b} · {c} ({d}%)',
    },
    // A pie has no axes to name: the label is the name, drawn outside where there is room for it.
    series: [
      {
        type: 'pie',
        radius: ['0%', '68%'],
        center: ['50%', '52%'],
        data: slices,
        label: { color: palette.text, fontSize: 11, formatter: '{b}' },
        labelLine: { lineStyle: { color: palette.line }, length: 8, length2: 8 },
        itemStyle: { borderColor: palette.surface, borderWidth: 1 },
      },
    ],
  }
}

function scatterOption(
  { points, x, y }: { points: [number, number][]; x: string; y: string },
  palette: Palette,
): EChartsOption {
  return {
    animation: false,
    tooltip: {
      trigger: 'item',
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
    },
    grid: { left: 12, right: 18, top: 18, bottom: 8, containLabel: true },
    xAxis: {
      type: 'value',
      name: x,
      nameLocation: 'middle',
      nameGap: 22,
      nameTextStyle: { color: palette.text, fontSize: 11 },
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, formatter: (value: number) => tick(value) },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.5 } },
      scale: true,
    },
    yAxis: {
      type: 'value',
      name: y,
      nameTextStyle: { color: palette.text, fontSize: 11 },
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, formatter: (value: number) => tick(value) },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.5 } },
      scale: true,
    },
    series: [
      {
        type: 'scatter',
        symbolSize: 5,
        data: points,
        itemStyle: { color: palette.hues[0], opacity: 0.5 },
      },
    ],
  }
}

function boxOption(
  { boxes, name }: Extract<Drawn, { shape: 'boxes' }>,
  palette: Palette,
): EChartsOption {
  return {
    animation: false,
    tooltip: {
      trigger: 'item',
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
    },
    grid: { left: 12, right: 14, top: 12, bottom: 8, containLabel: true },
    xAxis: {
      type: 'category',
      data: boxes.map((one) => one.name),
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, hideOverlap: true },
    },
    yAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, formatter: (value: number) => tick(value) },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.6 } },
      scale: true,
    },
    series: [
      {
        type: 'boxplot',
        name,
        data: boxes.map((one) => one.stats),
        boxWidth: ['18%', '46%'],
        itemStyle: { color: 'transparent', borderColor: palette.hues[0], borderWidth: 1.2 },
      },
    ],
  }
}

function gaugeOption(
  { value, max, name }: Extract<Drawn, { shape: 'gauge' }>,
  palette: Palette,
): EChartsOption {
  return {
    animation: false,
    series: [
      {
        type: 'gauge',
        min: 0,
        max,
        startAngle: 210,
        endAngle: -30,
        radius: '82%',
        center: ['50%', '56%'],
        progress: { show: true, width: 10, itemStyle: { color: palette.hues[0] } },
        axisLine: { lineStyle: { width: 10, color: [[1, palette.line]] } },
        axisTick: { show: false },
        splitLine: { show: false },
        pointer: { show: false },
        axisLabel: {
          color: palette.text,
          fontSize: 10,
          distance: 14,
          formatter: (next: number) => tick(next),
        },
        detail: {
          valueAnimation: false,
          offsetCenter: [0, '6%'],
          fontSize: 26,
          color: palette.ink,
          formatter: (next: number) => tick(next),
        },
        title: { show: Boolean(name), offsetCenter: [0, '34%'], color: palette.text, fontSize: 12, width: 140, overflow: 'truncate' },
        data: [{ value, name }],
      },
    ],
  }
}

function matrixOption(
  drawn: { rows: string[]; columns: string[]; cells: (number | null)[]; kind: 'heatmap' | 'sankey' },
  palette: Palette,
): EChartsOption {
  if (drawn.kind === 'sankey') {
    // One link per (row, column) that has a number: the two dimensions are the two banks of the
    // flow, and the number is what runs between them.
    const links: { source: string; target: string; value: number }[] = []
    drawn.rows.forEach((row, ri) => {
      drawn.columns.forEach((column, ci) => {
        const value = drawn.cells[ri * drawn.columns.length + ci]
        if (value !== null && value !== 0) links.push({ source: row, target: column, value })
      })
    })
    const names = [...new Set([...drawn.rows, ...drawn.columns])]
    return {
      animation: false,
      tooltip: {
        trigger: 'item',
        backgroundColor: palette.surface,
        borderColor: palette.line,
        borderWidth: 1,
        padding: [6, 8],
        textStyle: { color: palette.ink, fontSize: 12 },
      },
      series: [
        {
          type: 'sankey',
          left: 8,
          right: 8,
          top: 8,
          bottom: 8,
          nodeGap: 10,
          nodeWidth: 10,
          data: names.map((name) => ({ name })),
          links,
          label: { color: palette.ink, fontSize: 11 },
          lineStyle: { color: 'gradient', opacity: 0.28, curveness: 0.5 },
          itemStyle: { borderWidth: 0 },
          color: palette.hues,
        },
      ],
    }
  }

  const values = drawn.cells.filter((one): one is number => one !== null)
  return {
    animation: false,
    tooltip: {
      position: 'top',
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
    },
    grid: { left: 12, right: 62, top: 10, bottom: 8, containLabel: true },
    xAxis: {
      type: 'category',
      data: drawn.columns,
      splitArea: { show: true },
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11 },
    },
    yAxis: {
      type: 'category',
      data: drawn.rows,
      splitArea: { show: true },
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11 },
    },
    // The shade is the number: the scale is the answer's own range, so a flat grid still reads. It
    // stands on the right, where it cannot sit on the axis labels underneath the grid.
    visualMap: {
      min: values.length > 0 ? Math.min(...values) : 0,
      max: values.length > 0 ? Math.max(...values) : 1,
      calculable: true,
      orient: 'vertical',
      right: 4,
      top: 'center',
      itemHeight: 90,
      textStyle: { color: palette.text, fontSize: 10 },
      inRange: { color: [palette.hues[0], palette.hues[2] ?? palette.hues[0]] },
    },
    series: [
      {
        type: 'heatmap',
        data: drawn.cells.map((value, at) => [
          at % drawn.columns.length,
          Math.floor(at / drawn.columns.length),
          value,
        ]),
        label: { show: drawn.cells.length <= 60, color: palette.ink, fontSize: 10 },
        itemStyle: { borderColor: palette.surface, borderWidth: 1 },
      },
    ],
  }
}

function radarOption(
  drawn: { indicators: string[]; series: { name: string; values: (number | null)[] }[] },
  palette: Palette,
): EChartsOption {
  return {
    animation: false,
    tooltip: {
      trigger: 'item',
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
    },
    legend: {
      bottom: 0,
      icon: 'circle',
      itemWidth: 7,
      itemHeight: 7,
      textStyle: { color: palette.text, fontSize: 11 },
    },
    radar: {
      center: ['50%', '46%'],
      radius: '62%',
      indicator: drawn.indicators.map((name) => ({ name })),
      axisName: { color: palette.text, fontSize: 11 },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.7 } },
      splitArea: { areaStyle: { color: ['transparent'] } },
      axisLine: { lineStyle: { color: palette.line, opacity: 0.7 } },
    },
    series: [
      {
        type: 'radar',
        data: drawn.series.map((one, at) => ({
          name: one.name,
          value: one.values.map((value) => value ?? 0),
          lineStyle: { width: 1.5, color: palette.hues[at % palette.hues.length] },
          itemStyle: { color: palette.hues[at % palette.hues.length] },
          areaStyle: { opacity: 0.12, color: palette.hues[at % palette.hues.length] },
        })),
      },
    ],
  }
}

function waterfallOption(
  { labels, values }: { labels: string[]; values: number[] },
  palette: Palette,
): EChartsOption {
  // Each bar starts where the last one ended, so the picture is the steps between the values plus
  // the total they arrive at. The base is a transparent bar holding the space under the step.
  const base: number[] = []
  const step: number[] = []
  let running = 0
  for (const value of values) {
    base.push(Math.min(running, running + value))
    step.push(Math.abs(value))
    running += value
  }
  const hue = palette.hues[0]
  return {
    animation: false,
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
    },
    grid: { left: 12, right: 14, top: 12, bottom: 8, containLabel: true },
    xAxis: {
      type: 'category',
      data: labels,
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, hideOverlap: true },
    },
    yAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, formatter: (value: number) => tick(value) },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.6 } },
    },
    series: [
      { type: 'bar', stack: 'waterfall', silent: true, itemStyle: { color: 'transparent' }, data: base },
      {
        type: 'bar',
        stack: 'waterfall',
        barCategoryGap: '35%',
        data: step.map((value, at) => ({
          value,
          itemStyle: { color: hue, opacity: values[at] >= 0 ? 0.85 : 0.45, borderRadius: 2 },
        })),
      },
    ],
  }
}

function funnelOption(slices: Colored<Slice>[], palette: Palette): EChartsOption {
  // Widest at the top: a funnel is read as a fall-off, so the order of the rows is the order of the
  // stages and is not sorted away.
  return {
    animation: false,
    tooltip: {
      trigger: 'item',
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
      formatter: '{b} · {c}',
    },
    series: [
      {
        type: 'funnel',
        top: 10,
        bottom: 10,
        left: '8%',
        right: '8%',
        minSize: '12%',
        gap: 2,
        data: slices,
        label: { color: palette.ink, fontSize: 11, position: 'inside' },
        itemStyle: { borderColor: palette.surface, borderWidth: 1 },
      },
    ],
  }
}

function sunburstOption(nodes: Colored<TreeNode>[], palette: Palette): EChartsOption {
  function branch(node: TreeNode, color: string, depth: number): Colored<TreeNode> {
    return {
      ...node,
      itemStyle: { color, opacity: Math.max(0.6, 1 - depth * 0.15) },
      children: node.children?.map((one) => branch(one, color, depth + 1)),
    }
  }
  const series: SunburstSeriesOption = {
    type: 'sunburst',
    data: nodes.map((node) => branch(node, node.itemStyle.color, 0)),
    radius: ['12%', '92%'],
    // The levels are the point: a ring is one dimension, and a slice of a ring is the next.
    // Clicking a slice zooms back out to the root; the levels are the navigation.
    nodeClick: 'rootToNode',
    emphasis: { focus: 'ancestor' },
    itemStyle: { borderColor: palette.surface, borderWidth: 1 },
    label: { color: palette.ink, fontSize: 10, rotate: 'radial' },
    levels: [{}, { r0: '12%', r: '46%' }, { r0: '46%', r: '72%' }, { r0: '72%', r: '92%' }],
  }
  return {
    animation: false,
    tooltip: {
      trigger: 'item',
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      textStyle: { color: palette.ink, fontSize: 12 },
    },
    series: [series],
  }
}
