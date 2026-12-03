import type { DashboardPanel } from '@console/types'
import { describeField, dimensionFieldOf, isScalarField } from '../../../chart-spec/model/field'
import type { ChartDisplayData, ChartDisplayValue } from '../../../chart-spec/render/ChartCard'

export interface PanelDimension {
  key: string
  label: string
  values: ChartDisplayValue[]
}

function displayValue(value: unknown): value is ChartDisplayValue {
  return value === null || typeof value === 'string' || typeof value === 'boolean' ||
    (typeof value === 'number' && Number.isFinite(value))
}

/** Distinct dimension values in this panel's returned rows, before any local filtering. */
export function panelDimensions(
  panel: Pick<DashboardPanel, 'question' | 'viz'>,
  data: ChartDisplayData,
): PanelDimension[] {
  const { question, viz } = panel
  if (!question || viz.kind === 'text') return []

  const positions = new Set(question.group ?? [])
  const groupExpressions = [...(question.groupKeys ?? []), ...(question.groupSets ?? []).flat()]
  const grouped = new Set(groupExpressions.map((expr) => JSON.stringify(expr)))
  const rawTable = viz.kind === 'table' && !positions.size && !grouped.size && !question.having?.length

  return question.select.flatMap(({ key, expr }, index) => {
    const column = data.columns.indexOf(key)
    if (column < 0) return []
    if (!positions.has(index + 1) && !grouped.has(JSON.stringify(expr))) {
      if (!rawTable) return []
      const field = dimensionFieldOf(expr)
      const leaf = field && describeField(data.shape, field.path).at(-1)?.column
      if (!leaf?.show || !isScalarField(leaf.type)) return []
    }
    const values = new Set<ChartDisplayValue>()
    for (const row of data.rows) {
      const value = row[column]
      if (displayValue(value)) values.add(value)
    }
    return [{ key, label: data.headers[column] ?? key, values: [...values] }]
  })
}
