// A line of text a drawing carries — a title, a header — can be written once or once per language.
//
// Written once it is a string, and everybody reads it: a fence is often a note to oneself, and
// asking for a language map there would be ceremony. Written per language it is a map keyed by the
// same tags the interface uses, because a dashboard panel is read by whoever opens it and its
// header should be in the language they read.
//
// The two spellings are one type and one reader, not two: a title and a panel's own label answer
// the same question, so they are resolved the same way.

import type { DatasetShape } from '@console/types'

/** A string or a map of text by language tag. */
export type Localized = string | Record<string, string>

/**
 * The text a reader of `locale` sees.
 *
 * Try the reader's locale, the panel fallback (en), then the first nonempty label.
 * Match tags case-insensitively, full tag before base language; ignore dataset defaults.
 */
export function pickText(
  value: Localized | undefined,
  locale: string,
  fallbackLocale = 'en',
): string | undefined {
  if (value === undefined) return undefined
  if (typeof value === 'string') return value.trim() || undefined

  const wanted = [locale, fallbackLocale]
    .map((tag) => tag.toLowerCase().trim())
    .flatMap((tag) => (tag.includes('-') ? [tag, tag.split('-')[0]] : [tag]))
  for (const tag of wanted) {
    const found = matchTag(value, tag)
    if (found) return found
  }
  for (const text of Object.values(value)) {
    const trimmed = text.trim()
    if (trimmed) return trimmed
  }
  return undefined
}

/**
 * The text written for exactly this language, if there is any.
 *
 * A header has two sources — a panel's own label and a dataset's display name — and a name in
 * the reader's language wins over a name in any other, whichever source wrote it. This is that
 * first, strict read; `pickText` is the lenient one that follows it.
 */
export function pickLanguage(value: Localized | undefined, locale: string): string | undefined {
  if (value === undefined) return undefined
  if (typeof value === 'string') return value.trim() || undefined

  const tag = locale.toLowerCase().trim()
  for (const wanted of tag.includes('-') ? [tag, tag.split('-')[0]] : [tag]) {
    const found = matchTag(value, wanted)
    if (found) return found
  }
  return undefined
}

function matchTag(value: Record<string, string>, tag: string): string | undefined {
  for (const [key, text] of Object.entries(value)) {
    if (key.toLowerCase().trim() !== tag) continue
    const trimmed = text.trim()
    if (trimmed) return trimmed
  }
  return undefined
}

// A dataset declares a display name per language for each column and measure, but an answer
// carries only the keys its question selected. Most keys are the field's own name; a bucket or an
// aggregate is written under a derived one (`ordered_at_month`, `sum_amount`), so the question's
// select list is what ties such a key back to the field whose label it should be read under.
/** Display names by every key an answer may carry a column under. */
export function fieldLabelsOf(
  shape: DatasetShape | undefined,
  question?: Record<string, unknown>,
): Record<string, Localized> {
  const labels: Record<string, Localized> = {}
  if (!shape) return labels

  const byName = new Map<string, Localized>()
  for (const one of [...shape.columns, ...shape.measures]) {
    if (!one.labels || Object.keys(one.labels).length === 0) continue
    byName.set(one.name, one.labels)
    labels[one.name] = one.labels
  }

  const select = Array.isArray(question?.select) ? question.select : []
  for (const entry of select) {
    if (!isRecord(entry) || typeof entry.key !== 'string' || !entry.key) continue
    const text = byName.get(selectedField(entry))
    if (text) labels[entry.key] = text
  }
  return labels
}

/** The field a select entry reads: a column, a measure, or the first argument of a call. */
function selectedField(entry: Record<string, unknown>): string {
  const expr = isRecord(entry.expr) ? entry.expr : undefined
  if (!expr) return ''
  if (typeof expr.name === 'string' && expr.name) return expr.name
  const args = Array.isArray(expr.args) ? expr.args : []
  const first = isRecord(args[0]) ? args[0] : undefined
  return first && typeof first.name === 'string' ? first.name : ''
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}
