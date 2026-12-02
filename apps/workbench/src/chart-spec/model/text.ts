// A line of text a drawing carries — a title, a header — can be written once or once per language.
//
// Written once it is a string, and everybody reads it: a fence is often a note to oneself, and
// asking for a language map there would be ceremony. Written per language it is a map keyed by the
// same tags the interface uses, because a dashboard panel is read by whoever opens it and its
// header should be in the language they read.
//
// The two spellings are one type and one reader, not two: a title and a panel's own label answer
// the same question, so they are resolved the same way.

import type { DatasetPanelQuestion, DatasetShape } from '@console/types'
import { fieldDisplayName } from '@console/components/dataset/fields/fieldMetadata'
import { catalogs, locales } from '@console/i18n/locales'
import { describeField, dimensionFieldOf, EXPANDED_COUNT_KEY, fieldPathLabel, fieldPathOf, isNestedField } from './field'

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

  return matchTag(value, locale.toLowerCase().trim())
}

export function outputLabel(
  own: Localized | undefined, declared: Localized | undefined, locale: string,
  panelLocale?: string, fieldLocale?: string,
): string | undefined {
  return pickLanguage(own, locale) ?? pickLanguage(declared, locale) ??
    pickText(own, locale, panelLocale) ?? pickText(declared, locale, fieldLocale)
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
  question?: DatasetPanelQuestion,
): Record<string, Localized> {
  const labels: Record<string, Localized> = {}

  const byName = new Map<string, Localized>()
  for (const one of [...(shape?.columns ?? []), ...(shape?.measures ?? [])]) {
    if (!one.labels || Object.keys(one.labels).length === 0) continue
    byName.set(one.name, one.labels)
    labels[one.name] = one.labels
  }

  for (const entry of question?.select ?? []) {
    if (question?.expandArrays?.length && entry.key === EXPANDED_COUNT_KEY && entry.expr.fn === 'count' && !entry.expr.args?.length) {
      const key = question.expandArrays.length === 1 ? 'dashboards.elementCount' : 'dashboards.expandedRowCount'
      labels[entry.key] = Object.fromEntries(locales.map((locale) => [locale, catalogs[locale].messages[key]]))
      continue
    }
    const path = dimensionFieldOf(entry.expr)?.path ?? fieldPathOf(entry.expr.args?.[0])
    if (path && isNestedField(path)) {
      const steps = describeField(shape, path)
      if (steps.length) {
        const fallback = shape?.defaultLocale ?? 'en'
        const locales = new Set([fallback, ...steps.flatMap(({ column }) => Object.keys(column.labels ?? {}))])
        labels[entry.key] = Object.fromEntries([...locales].map((locale) => [locale,
          fieldPathLabel(shape, path, (column) => fieldDisplayName(column, fallback, locale))]))
      } else {
        labels[entry.key] = path
      }
      continue
    }
    const text = entry.expr.kind === 'definition' ? '@' + entry.expr.name : byName.get(path ?? '')
    if (text) labels[entry.key] = text
  }
  return labels
}
