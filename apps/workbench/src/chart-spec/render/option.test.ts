import { expect, it } from 'vitest'
import { chartLegend, chartOption, chartPalette, legendMeasures, type Drawn, type DrawnSeries } from './option'

const series: DrawnSeries[] = [
  { name: 'Direct', type: 'bar', axis: 'left', stackGroup: 'revenue', values: [30, -9, 0, null, -6], format: { unit: 'currency', currency: 'USD' } },
  { name: 'Partner', type: 'bar', axis: 'left', stackGroup: 'revenue', values: [10, 3, 0, null, -2] },
  { name: 'Count', type: 'bar', axis: 'left', stackGroup: 'orders', values: [8, 0, 0, null, 0] },
  { name: 'Target', type: 'bar', axis: 'right', values: [12, 8, 0, null, 0] },
]
const labels = ['North', 'South', 'Zero', 'Missing', 'Negative']
const references = [{ value: 50, label: 'Target', axis: 'left', tone: 'accent', kind: 'const' }] as const

it('normalizes signed shares by category, axis and measure without adding missing values', () => {
  const options = chartOption({ shape: 'cartesian', stack: 'percent', labels, series, references: [...references] }, chartPalette())
  expect(options.series).toMatchObject([
    { stack: 'left:revenue', stackStrategy: 'samesign', data: [0.75, -0.75, 0, null, -0.75] },
    { stack: 'left:revenue', data: [0.25, 0.25, 0, null, -0.25] },
    { stack: 'left:orders', data: [1, 0, 0, null, 0] },
    { stack: 'right:', yAxisIndex: 1, data: [1, 1, 0, null, 0] },
  ])
  expect(options.yAxis).toMatchObject([{ min: -1, max: 1 }, { min: -1, max: 1 }])
  expect(options.series).not.toContainEqual(expect.objectContaining({ markLine: expect.anything() }))
  const [axis] = options.yAxis as [{ axisLabel: { formatter: (value: number) => string } }]
  expect(axis.axisLabel.formatter(0.5)).toBe('50%')
  const tooltip = options.tooltip as { formatter: (data: unknown) => string }
  expect(tooltip.formatter({ seriesIndex: 0, dataIndex: 0, axisValueLabel: 'North', value: 0.75 })).toContain('75%</b> ($30)')
})

it('stacks same-sign filled lines in absolute mode and overlays them in grouped mode', () => {
  const data = { shape: 'cartesian' as const, area: true, labels, references: [...references],
    series: series.slice(0, 2).map((one): DrawnSeries => ({ ...one, type: 'line' })),
  }
  const palette = chartPalette()
  const stacked = chartOption({ ...data, stack: 'stacked' }, palette)
  const grouped = chartOption({ ...data, stack: 'grouped' }, palette)
  expect(stacked.series).toMatchObject([{ type: 'line', stack: 'left:revenue', stackStrategy: 'samesign', data: series[0].values },
    { type: 'line', stack: 'left:revenue', data: series[1].values }])
  expect(stacked.yAxis).toMatchObject({ max: 54 })
  expect(grouped.series).not.toContainEqual(expect.objectContaining({ stack: expect.anything() }))
})

it('filters a dimension across both axes and renormalizes each measure against the visible values', () => {
  const drawn: Drawn = {
    shape: 'cartesian', stack: 'percent', labels,
    series: [
      { ...series[0], dimensionValue: 'Direct', measureLabel: 'Revenue' },
      { ...series[1], dimensionValue: 'Partner', measureLabel: 'Revenue' },
      { ...series[0], name: 'Count · Direct', dimensionValue: 'Direct', axis: 'right', stackGroup: 'orders', measureLabel: 'Count' },
      { ...series[1], name: 'Count · Partner', dimensionValue: 'Partner', axis: 'right', stackGroup: 'orders', measureLabel: 'Count' },
    ],
  }
  const palette = chartPalette()
  expect(chartLegend(drawn)).toEqual(['Direct', 'Partner'])
  expect(legendMeasures(drawn)).toMatchObject([{ name: 'Revenue', style: { pattern: 'solid' } }, { name: 'Count', style: { pattern: 'diagonal' } }])
  const option = chartOption(drawn, palette, new Set(['Direct']))
  expect(option.legend).toBeUndefined()
  expect(option.yAxis).toHaveLength(2)
  expect(chartOption(drawn, palette, new Set(['Partner']), new Set(['orders'])).series).toMatchObject([
    { name: 'Direct', itemStyle: { color: palette.hues[0] } },
  ])
  expect(option.series).toMatchObject([
    { name: 'Partner', yAxisIndex: 0, data: [1, 1, 0, null, -1], itemStyle: { color: palette.hues[1] } },
    { name: 'Count · Partner', yAxisIndex: 1, data: [1, 1, 0, null, -1], itemStyle: {
      color: palette.hues[1], decal: { rotation: Math.PI / 4 },
    } },
  ])
  const line = chartOption({ ...drawn, area: true, series: drawn.series.map((one) => ({ ...one, type: 'line' as const })) }, palette, new Set(['Direct']))
  expect(line.series).toMatchObject([{ lineStyle: { type: 'solid' }, symbol: 'circle' }, { lineStyle: { type: 'dashed' }, symbol: 'diamond' }])
  const tooltip = option.tooltip as { formatter: (data: unknown) => string }
  expect(tooltip.formatter({ seriesIndex: 1, dataIndex: 0, value: 1 })).toContain('Count · Partner <b>100%</b> (10)')
})

it('hides categories across bars, earlier periods and tooltip changes without moving their colours', () => {
  const drawn: Drawn = { shape: 'cartesian', categoryLegend: true, showValues: true, labels: ['East', 'West', 'East', ''],
    series: [
      { type: 'bar', axis: 'left', name: 'Sales', values: [30, 21, 15, null], changes: [['+50%'], ['+5%'], ['-25%'], []] },
      { type: 'line', axis: 'left', name: 'Earlier', prior: { index: 0, kind: 'previous' }, values: [20, 20, 20, 12] },
    ],
  }
  const palette = chartPalette()
  expect(chartLegend(drawn)).toEqual(['East', 'West', ''])
  const filtered = chartOption(drawn, palette, new Set(['East']))
  expect(filtered.xAxis).toMatchObject({ data: ['West', ''] })
  expect(filtered.series).toMatchObject([
    { data: [{ value: 21, itemStyle: { color: palette.hues[1] }, label: { position: 'insideTop' } },
      { value: null, itemStyle: { color: palette.hues[2] } }] },
    { data: [20, 12] },
  ])
  const tooltip = filtered.tooltip as { formatter: (data: unknown) => string }
  expect(tooltip.formatter({ seriesIndex: 0, dataIndex: 0, value: 21 })).toContain('+5%')
  const withoutPrior = chartOption(drawn, palette, new Set(['West']), new Set([legendMeasures(drawn)[1].key]))
  expect(withoutPrior.series).toMatchObject([{ data: [{ value: 30 }, { value: 15 }, { value: null }] }])
  expect(chartOption(drawn, palette).xAxis).toMatchObject({ data: ['East', 'West', 'East', ''] })
})

it('includes a single split value and keeps the metric legend for charts with axis-only dimensions', () => {
  const drawn: Drawn = { shape: 'cartesian', labels, series }
  const palette = chartPalette()
  expect(chartLegend(drawn)).toEqual([])
  const measures = legendMeasures(drawn)
  expect(measures.map(({ name }) => name)).toEqual(['Direct', 'Partner', 'Count', 'Target'])
  const option = chartOption(drawn, palette, new Set(), new Set([measures[0].key]))
  expect(option.legend).toBeUndefined()
  expect(option.series).toMatchObject([
    { name: 'Partner', itemStyle: { color: palette.hues[1] } }, { name: 'Count' }, { name: 'Target' },
  ])
  expect(chartLegend({ ...drawn, series: [{ ...series[0], dimensionValue: 'Direct' }] })).toEqual(['Direct'])
})

it.each(['slice', 'funnel'] as const)('hides %s categories without changing the color of remaining values', (shape) => {
  const drawn: Drawn = {
    shape, slices: [{ name: 'A', value: 30 }, { name: 'B', value: 10 }, { name: 'A', value: 20 }],
  }
  const palette = chartPalette()
  expect(chartLegend(drawn)).toEqual(['A', 'B'])
  expect(chartOption(drawn, palette, new Set(['A'])).series).toMatchObject([
    { data: [{ name: 'B', value: 10, itemStyle: { color: palette.hues[1] } }] },
  ])
})

it('hides a top-level sunburst legend branch with its descendants', () => {
  const drawn: Drawn = {
    shape: 'hierarchy', nodes: [
      { name: 'A', children: [{ name: 'one', value: 30 }] },
      { name: 'B', children: [{ name: 'one', value: 10 }] },
    ],
  }
  const palette = chartPalette()
  expect(chartLegend(drawn)).toEqual(['A', 'B'])
  expect(chartOption(drawn, palette, new Set(['A'])).series).toMatchObject([
    { data: [{ name: 'B', children: [{ name: 'one', value: 10, itemStyle: { color: palette.hues[1] } }], itemStyle: { color: palette.hues[1] } }] },
  ])
})
