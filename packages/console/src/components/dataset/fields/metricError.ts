import type { DatasetShape, SQLRunError } from '../../../types'
import type { I18n } from '../../../i18n'
import { fieldDisplayName } from './fieldMetadata'

export function metricError(error: SQLRunError | undefined, { t, locale }: Pick<I18n, 't' | 'locale'>, shape?: DatasetShape) {
  if (error?.code !== 'metric_constraint_unsatisfied') return
  const problems = error.details?.violations
  if (!problems?.length) return error.message
  return problems.map((one) => {
    const label = (name: string) => {
      const definition = !one.line && shape?.dataDefinitions?.find((item) => item.name === name)
      return definition ? fieldDisplayName(definition, shape?.defaultLocale ?? 'en', locale)
        : (one.alias ? one.alias + '.' : '') + '@' + name
    }
    const conditions = one.conditions.map(label).join(t(one.mode === 'any' ? 'datasets.conditionsOr' : 'datasets.conditionsAnd'))
    const metric = label(one.metric)
    if (!one.line) return t('datasets.chartRequirement', { metric, conditions })
    const key = one.reason === 'missing' ? 'datasets.definitionMissing'
      : one.issue === 'or' ? 'datasets.definitionWide'
      : one.issue === 'negated' ? 'datasets.definitionNegated' : 'datasets.definitionPredicate'
    const message = t(key, { metric, conditions })
    return t('datasets.definitionPosition', { line: one.line, column: one.column ?? 1, message })
  }).join(' ')
}

/** Translate the parser's one-based Unicode position to an editor offset. */
export function metricErrorOffset(error: SQLRunError | undefined, sql: string) {
  if (error?.code !== 'metric_constraint_unsatisfied') return
  const problem = error.details?.violations?.[0]
  if (!problem?.line || !problem.column) return
  const lines = sql.split('\n')
  const row = lines[problem.line - 1]
  if (row === undefined) return
  const preceding = lines.slice(0, problem.line - 1).reduce((n, line) => n + line.length + 1, 0)
  return preceding + [...row].slice(0, problem.column - 1).join('').length
}
