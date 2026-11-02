import type { EChartsOption } from 'echarts'
import type { SunburstSeriesOption } from 'echarts/charts'
import { tick } from './format'

/** One drawn key, as far as the drawing is concerned: a name, a shape, a side and its numbers. */
export interface DrawnSeries {
  name: string
  type: 'bar' | 'line'
  axis: 'left' | 'right'
  /** A gap is a row the answer had no number for; it is drawn as a gap, not as a zero. */
  values: (number | null)[]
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
}

const VARS = {
  stroke: '--chart-stroke',
  text: '--text-tertiary',
  line: '--border-medium',
  surface: '--surface-popover',
  ink: '--text-primary',
} as const

const HUE_VARS = ['--chart-series-1', '--chart-series-2', '--chart-series-3', '--chart-series-4']

const FALLBACK: Palette = {
  stroke: 'rgb(37, 99, 235)',
  text: 'rgb(107, 114, 128)',
  line: 'rgb(209, 213, 219)',
  surface: 'rgb(255, 255, 255)',
  ink: 'rgb(31, 41, 55)',
  hues: ['rgb(37, 99, 235)', 'rgb(4, 120, 87)', 'rgb(180, 83, 9)', 'rgb(220, 38, 38)'],
}

// A custom property is read at its computed value, so `var(--blue-600)` arrives as "37 99 235" —
// three numbers, which is the one shape canvas can be handed without a CSS parser in between.
export function chartPalette(): Palette {
  const style = getComputedStyle(document.documentElement)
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
  }
}

function cartesianOption(
  {
    labels,
    series,
    stack,
    area,
  }: {
    labels: string[]
    series: DrawnSeries[]
    stack?: 'grouped' | 'stacked' | 'percent'
    area?: boolean
  },
  palette: Palette,
): EChartsOption {
  const hue = (at: number) => palette.hues[at % palette.hues.length]
  const twoAxes = series.some((one) => one.axis === 'right')
  // A legend is only worth its row when there is more than one thing to name.
  const named = series.length > 1
  const onlyLines = series.every((one) => one.type === 'line')

  const valueAxis = (show: boolean, split: boolean) => ({
    type: 'value' as const,
    show,
    // A line is read as a shape, so it takes the range its values have. A bar is read as a
    // length, so it starts at zero — anything else makes 3% look like a doubling.
    scale: onlyLines,
    axisLine: { show: false },
    axisTick: { show: false },
    axisLabel: { color: palette.text, fontSize: 11, formatter: (value: number) => tick(value) },
    splitLine: { show: split, lineStyle: { color: palette.line, opacity: 0.6 } },
  })

  return {
    // Nothing moves on its own: a chart in a conversation is read, quoted and compared, and one
    // that is still settling when it is looked at reads as if the number were uncertain.
    animation: false,
    // The canvas cannot carry padding (echarts sizes it from the element's client box, which
    // counts padding), so the inset from the card's edge is the grid's — and with `containLabel`
    // it is an inset around the labels rather than around the plot.
    grid: { left: 12, right: twoAxes ? 18 : 14, top: named ? 26 : 10, bottom: 8, containLabel: true },
    legend: named
      ? {
          top: 0,
          left: 0,
          icon: 'circle',
          itemWidth: 7,
          itemHeight: 7,
          itemGap: 14,
          textStyle: { color: palette.text, fontSize: 11 },
          data: series.map((one) => one.name),
        }
      : undefined,
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: onlyLines ? 'line' : 'shadow' },
      backgroundColor: palette.surface,
      borderColor: palette.line,
      borderWidth: 1,
      padding: [6, 8],
      // The whole number, not the shortened form the axis shows: this is where somebody reads
      // the value rather than its shape.
      textStyle: { color: palette.ink, fontSize: 12 },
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
    yAxis: twoAxes ? [valueAxis(true, true), valueAxis(true, false)] : valueAxis(true, true),
    series: series.map((one, at) => ({
      name: one.name,
      type: one.type,
      yAxisIndex: one.axis === 'right' ? 1 : 0,
      data: one.values,
      // A gap where the answer had no number, rather than a line drawn through it as if it had one.
      connectNulls: false,
      ...(one.type === 'line'
        ? {
            showSymbol: one.values.length <= 24,
            symbolSize: 4,
            lineStyle: { width: 1.5, color: hue(at) },
            itemStyle: { color: hue(at) },
            ...(area ? { areaStyle: { color: hue(at), opacity: 0.16 } } : {}),
          }
        : {
            // Spacing stated as the gap, not the bar: a card is a column wide now, and three bars
            // at a fixed 36px are three sticks with a field of white between them.
            barCategoryGap: '35%',
            // A stack is only a stack if every bar says the same thing, and a percentage stack says
            // it over a category rather than over the whole picture.
            ...(stack && stack !== 'grouped'
              ? { stack: 'one', ...(stack === 'percent' ? { stackStrategy: 'all' as const } : {}) }
              : {}),
            itemStyle: { color: hue(at), opacity: 0.85, borderRadius: [2, 2, 0, 0] },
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
      series: DrawnSeries[]
      stack?: 'grouped' | 'stacked' | 'percent'
      /** Lines with the space under them filled: an area chart is that and nothing else. */
      area?: boolean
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
      /** Indexed row-major, then by measure: `(row * columns.length + column) * measures.length + m`. */
      cells: (number | null)[]
    }
  /** The five numbers that make a box, one box per value of the axis. */
  | { shape: 'boxes'; boxes: { name: string; stats: [number, number, number, number, number] }[] }
  /** One number against a ceiling. */
  | { shape: 'gauge'; value: number; max: number }
  /** One point per row, read off two columns. */
  | { shape: 'points'; points: [number, number][]; x: string; y: string }

/** One entry point: the drawing asks what it has been handed, not which kind asked for it. */
export function chartOption(drawn: Drawn, palette: Palette): EChartsOption {
  if (drawn.shape === 'slice') return pieOption(drawn.slices, palette)
  if (drawn.shape === 'funnel') return funnelOption(drawn.slices, palette)
  if (drawn.shape === 'hierarchy') return sunburstOption(drawn.nodes, palette)
  if (drawn.shape === 'matrix') return matrixOption(drawn, palette)
  if (drawn.shape === 'radar') return radarOption(drawn, palette)
  if (drawn.shape === 'waterfall') return waterfallOption(drawn, palette)
  if (drawn.shape === 'boxes') return boxOption(drawn, palette)
  if (drawn.shape === 'gauge') return gaugeOption(drawn, palette)
  if (drawn.shape === 'points') return scatterOption(drawn, palette)
  // A grid is a table; the app draws it, not the canvas.
  if (drawn.shape === 'grid') return {}
  return cartesianOption(drawn, palette)
}

function pieOption(slices: Slice[], palette: Palette): EChartsOption {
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
        data: slices.map((one) => ({ name: one.name, value: one.value })),
        label: { color: palette.text, fontSize: 11, formatter: '{b}' },
        labelLine: { lineStyle: { color: palette.line }, length: 8, length2: 8 },
        itemStyle: { borderColor: palette.surface, borderWidth: 1 },
        color: palette.hues,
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
  { boxes }: { boxes: { name: string; stats: [number, number, number, number, number] }[] },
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
        data: boxes.map((one) => one.stats),
        boxWidth: ['18%', '46%'],
        itemStyle: { color: 'transparent', borderColor: palette.hues[0], borderWidth: 1.2 },
      },
    ],
  }
}

function gaugeOption(
  { value, max }: { value: number; max: number },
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
        data: [{ value }],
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

function funnelOption(slices: Slice[], palette: Palette): EChartsOption {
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
        data: slices.map((one, at) => ({ name: one.name, value: one.value, itemStyle: { color: palette.hues[at % palette.hues.length] } })),
        label: { color: palette.ink, fontSize: 11, position: 'inside' },
        itemStyle: { borderColor: palette.surface, borderWidth: 1 },
      },
    ],
  }
}

function sunburstOption(nodes: TreeNode[], palette: Palette): EChartsOption {
  const series: SunburstSeriesOption = {
    type: 'sunburst',
    data: nodes,
    radius: ['12%', '92%'],
    // The levels are the point: a ring is one dimension, and a slice of a ring is the next.
    // Clicking a slice zooms back out to the root; the levels are the navigation.
    nodeClick: 'rootToNode',
    emphasis: { focus: 'ancestor' },
    itemStyle: { borderColor: palette.surface, borderWidth: 1 },
    label: { color: palette.ink, fontSize: 10, rotate: 'radial' },
    levels: [{}, { r0: '12%', r: '46%' }, { r0: '46%', r: '72%' }, { r0: '72%', r: '92%' }],
    color: palette.hues,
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
