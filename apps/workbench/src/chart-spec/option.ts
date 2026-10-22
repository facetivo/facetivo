import type { EChartsOption } from 'echarts'
import { tick } from './format'
import type { ChartKind } from './spec'

/** The two kinds this file can lay out: a table and a number are drawn by the app, not here. */
export type DrawnKind = Exclude<ChartKind, 'table' | 'number'>

// Colours are read off the page rather than written down here. The theme is a set of custom
// properties on <html>, so a chart that copied its colours would be the one thing still in the
// old theme after a switch.
export interface Palette {
  /** The line, and the bars. */
  stroke: string
  /** Axis labels and the numbers on them. */
  text: string
  /** The axis itself and the rules across the plot. */
  line: string
  /** The tooltip's own surface: it sits on top of the page and has to carry its own contrast. */
  surface: string
  ink: string
}

const VARS: Record<keyof Palette, string> = {
  stroke: '--chart-stroke',
  text: '--text-tertiary',
  line: '--border-medium',
  surface: '--surface-popover',
  ink: '--text-primary',
}

const FALLBACK: Palette = {
  stroke: 'rgb(37, 99, 235)',
  text: 'rgb(107, 114, 128)',
  line: 'rgb(209, 213, 219)',
  surface: 'rgb(255, 255, 255)',
  ink: 'rgb(31, 41, 55)',
}

// A custom property is read at its computed value, so `var(--blue-600)` arrives as "37 99 235" —
// three numbers, which is the one shape canvas can be handed without a CSS parser in between.
export function chartPalette(): Palette {
  const style = getComputedStyle(document.documentElement)
  const read = (name: keyof Palette) => {
    const raw = style.getPropertyValue(VARS[name]).trim()
    return raw ? `rgb(${raw.split(/\s+/).join(', ')})` : FALLBACK[name]
  }
  return {
    stroke: read('stroke'),
    text: read('text'),
    line: read('line'),
    surface: read('surface'),
    ink: read('ink'),
  }
}

export function chartOption({
  kind,
  labels,
  values,
  palette,
}: {
  kind: DrawnKind
  labels: string[]
  values: number[]
  palette: Palette
}): EChartsOption {
  return {
    // Nothing moves on its own: a chart in a conversation is read, quoted and compared, and one
    // that is still settling when it is looked at reads as if the number were uncertain.
    animation: false,
    // The canvas cannot carry padding (echarts sizes it from the element's client box, which
    // counts padding), so the inset from the card's edge is the grid's — and with `containLabel`
    // it is an inset around the labels rather than around the plot.
    grid: { left: 12, right: 14, top: 10, bottom: 8, containLabel: true },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: kind === 'bar' ? 'shadow' : 'line' },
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
      boundaryGap: kind === 'bar',
      axisLine: { lineStyle: { color: palette.line } },
      axisTick: { show: false },
      // More points than fit is the ordinary case for a series; the ones that do not fit are
      // dropped rather than set on top of each other.
      axisLabel: { color: palette.text, fontSize: 11, hideOverlap: true },
    },
    yAxis: {
      type: 'value',
      // A line is read as a shape, so it takes the range its values have. A bar is read as a
      // length, so it starts at zero — anything else makes 3% look like a doubling.
      scale: kind === 'line',
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: palette.text, fontSize: 11, formatter: (value: number) => tick(value) },
      splitLine: { lineStyle: { color: palette.line, opacity: 0.6 } },
    },
    series: [
      kind === 'line'
        ? {
            type: 'line',
            data: values,
            showSymbol: values.length <= 24,
            symbolSize: 4,
            lineStyle: { width: 1.5, color: palette.stroke },
            itemStyle: { color: palette.stroke },
          }
        : {
            type: 'bar',
            data: values,
            // Spacing stated as the gap, not the bar: a card is a column wide now, and three
            // bars at a fixed 36px are three sticks with a field of white between them. A share
            // of the slot also keeps thirty bars apart without a second rule.
            barCategoryGap: '35%',
            itemStyle: { color: palette.stroke, opacity: 0.85, borderRadius: [2, 2, 0, 0] },
          },
    ],
  }
}
