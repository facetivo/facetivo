// The rules the server also enforces, copied so a person sees the problem while typing instead of
// after a save. The server stays the authority — its message is what a refusal says — and these
// only decide whether the form is ready to be sent.
//
// Server: internal/business/data/datasets.go (datasetNamePattern, datasetSlugPattern,
// maxDatasetLabelRunes, maxDatasetDescriptionRunes) and checkTimeFormat.

import type { DatasetColumn } from '../types'

/**
 * A name the engine will accept back inside an expression, and the same rule the server applies:
 * letters of any script, digits after the first, `_`, space and `-`.
 */
const NAME = /^[\p{L}_][\p{L}\p{N}_ -]{0,62}$/u

/** A slug, which usually arrives from a table name. */
const SLUG = /^[a-z0-9][a-z0-9._-]{1,38}[a-z0-9]$/

export type Problem = '' | 'validation.nameRequired' | 'validation.nameShape' | 'validation.nameTaken'
  | 'validation.slugRequired' | 'validation.slugShape'
  | 'validation.expressionRequired' | 'validation.layoutRequired' | 'validation.unitRequired'

/** The shape of a column or a measure name, empty when it is usable. */
export function nameProblem(name: string, taken = false): Problem {
  const trimmed = name.trim()
  if (!trimmed) return 'validation.nameRequired'
  if (!NAME.test(trimmed)) return 'validation.nameShape'
  if (taken) return 'validation.nameTaken'
  return ''
}

export function slugProblem(slug: string): Problem {
  const trimmed = slug.trim()
  if (!trimmed) return 'validation.slugRequired'
  if (!SLUG.test(trimmed)) return 'validation.slugShape'
  return ''
}

export function expressionProblem(expression: string): Problem {
  return expression.trim() ? '' : 'validation.expressionRequired'
}

/** A column the engine already stores as a moment needs no layout: the value is a date, not text. */
const MOMENT_TYPES = ['date', 'time', 'datetime', 'instant']

/** How a declared time is stored: the shape every filter on it has to be written in. */
export function timeProblem(column: {
  temporal?: boolean
  dataType?: string
  format?: Record<string, unknown>
  fields?: DatasetColumn[]
  element?: DatasetColumn
  key?: DatasetColumn
  value?: DatasetColumn
}, recursive = false): Problem {
  if (recursive) {
    for (const child of [...column.fields ?? [], column.element, column.key, column.value]) {
      if (!child) continue
      const problem = timeProblem(child, true)
      if (problem) return problem
    }
  }
  if (!column.temporal) return ''
  if (column.dataType && MOMENT_TYPES.includes(column.dataType)) return ''
  const format = column.format ?? {}
  if (format.kind === 'layout') return typeof format.layout === 'string' && format.layout.trim() ? '' : 'validation.layoutRequired'
  if (format.kind === 'epoch') return typeof format.unit === 'string' && format.unit.trim() ? '' : 'validation.unitRequired'
  return 'validation.layoutRequired'
}
