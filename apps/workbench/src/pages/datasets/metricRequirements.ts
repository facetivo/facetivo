import type { DatasetDefinitionMetadata } from '@console/types'

export function metricRequirements(definitions: DatasetDefinitionMetadata[], metrics: (string | undefined)[], applied: string[]) {
  const refs = new Set(applied)
  return definitions.flatMap((metric) => {
    if (metric.kind !== 'metric' || !metrics.includes(metric.name) || !metric.requires?.conditions.length) return []
    const { mode, conditions } = metric.requires
    const missing = conditions.filter((name) => !refs.has(name))
    if (!missing.length || mode === 'any' && missing.length < conditions.length) return []
    return [{ metric, mode, missing }]
  })
}
