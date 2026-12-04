// A line of text a drawing carries — a title, a header — can be written once or once per language.
//
// Written once it is a string, and everybody reads it: a fence is often a note to oneself, and
// asking for a language map there would be ceremony. Written per language it is a map keyed by the
// same tags the interface uses, because a dashboard panel is read by whoever opens it and its
// header should be in the language they read.
//
// The two spellings are one type and one reader, not two: a title and a panel's own label answer
// the same question, so they are resolved the same way.

import type { DatasetPanelQuestion, DatasetQueryModel, DatasetShape } from '@console/types'
import { fieldDisplayName } from '@console/components/dataset/fields/fieldMetadata'
import { catalogs, locales, type Locale, type MessageKey } from '@console/i18n/locales'
import { describeField, dimensionFieldOf, EXPANDED_COUNT_KEY, fieldPathLabel, fieldPathOf, isNestedField } from './field'
import type { ChartPanel } from './spec'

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

const AGGREGATE_LABELS: Partial<Record<string, MessageKey>> = {
  count: 'dashboards.aggregateCount',
  count_distinct: 'dashboards.aggregateCountDistinct',
  sum: 'dashboards.aggregateSum',
  avg: 'dashboards.aggregateAvg',
  max: 'dashboards.aggregateMax',
  min: 'dashboards.aggregateMin',
}

function aggregateLabel(expr: DatasetQueryModel): MessageKey | undefined {
  if (expr.kind !== 'call' || !expr.fn) return
  if (expr.fn === 'percentile') {
    const fraction = expr.args?.[1]
    return fraction?.kind === 'literal' && fraction.type === 'number' && Number(fraction.value) === 0.9
      ? 'dashboards.aggregateP90' : 'dashboards.aggregatePercentile'
  }
  return AGGREGATE_LABELS[expr.fn === 'count' && expr.distinct ? 'count_distinct' : expr.fn]
}

function readableKey(key: string, locale: Locale): string {
  const spaced = key.replace(/([\p{Ll}\d])(\p{Lu})/gu, '$1 $2').replaceAll('_', ' ').trim()
  return spaced.charAt(0).toLocaleUpperCase(locale) + spaced.slice(1)
}

// A dataset declares a display name per language for each column and measure, but an answer
// carries only the keys its question selected. Most keys are the field's own name; a bucket or an
// aggregate is written under a derived one (`ordered_at_month`, `sum_amount`), so the question's
// select list is what ties such a key back to the field whose label it should be read under.
/** Display names by every key an answer may carry a column under. */
export function fieldLabelsOf(
  shape: DatasetShape | undefined,
  question?: DatasetPanelQuestion,
  { semantic = false }: { semantic?: boolean } = {},
): Record<string, Localized> {
  const labels: Record<string, Localized> = {}

  const byName = new Map<string, Record<string, string>>()
  for (const one of [...(shape?.columns ?? []), ...(shape?.measures ?? [])]) {
    if (!one.labels || Object.keys(one.labels).length === 0) continue
    byName.set(one.name, one.labels)
    labels[one.name] = one.labels
  }
  const definitions = new Map(shape?.dataDefinitions?.map(({ name, labels }) => [name, labels]))

  for (const entry of question?.select ?? []) {
    if (entry.expr.kind === 'definition' && entry.expr.name) {
      const declared = definitions.get(entry.expr.name)
      labels[entry.key] = declared && Object.keys(declared).length > 0 ? declared : entry.expr.name
      continue
    }
    if (question?.expandArrays?.length && entry.key === EXPANDED_COUNT_KEY && entry.expr.fn === 'count' && !entry.expr.args?.length) {
      const key = question.expandArrays.length === 1 ? 'dashboards.elementCount' : 'dashboards.expandedRowCount'
      labels[entry.key] = Object.fromEntries(locales.map((locale) => [locale, catalogs[locale].messages[key]]))
      continue
    }
    const path = dimensionFieldOf(entry.expr)?.path ?? fieldPathOf(entry.expr.args?.[0])
    if (semantic) {
      const aggregate = aggregateLabel(entry.expr)
      const fallback = shape?.defaultLocale ?? 'en'
      const named = path ? byName.get(path) : undefined
      if (path || aggregate) {
        const languages = named ? Object.keys(named).filter((tag) => pickLanguage(named, tag)) : locales
        labels[entry.key] = Object.fromEntries(languages.map((language) => {
          const locale = locales.find((tag) => language.toLowerCase().split('-')[0] === tag) ?? 'en'
          const text = !path ? '' : isNestedField(path)
            ? fieldPathLabel(shape, path, (column) => pickText(column.labels, locale, fallback) ?? readableKey(column.name, locale))
            : pickLanguage(named, language) ?? readableKey(path, locale)
          return [language, aggregate ? [catalogs[locale].messages[aggregate], text].filter(Boolean).join(' · ') : text]
        }))
        continue
      }
    }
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
    const text = byName.get(path ?? '')
    if (text) labels[entry.key] = text
  }
  return labels
}

/** An untitled structured panel can still say which fields it draws. */
export function structuredChartTitle(
  { question, viz, labels: authored, defaultLocale }: ChartPanel,
  labels: Record<string, Localized>,
  locale: Locale,
  fieldLocale?: string,
): string | undefined {
  const select = question?.select ?? []
  const grouped = new Set(question?.group ?? [])
  const fieldLabel = (key: string) => outputLabel(authored?.[key], labels[key], locale, defaultLocale, fieldLocale)
  const drawn = [...(viz.path ?? []), viz.x, viz.split].filter((key): key is string => Boolean(key))
  const dimension = select.find((entry, index) => grouped.has(index + 1) || drawn.includes(entry.key))
  const measure = select.find((entry, index) => !grouped.has(index + 1) && !drawn.includes(entry.key) && fieldLabel(entry.key))
  const by = dimension && fieldLabel(dimension.key)
  const value = measure && fieldLabel(measure.key)
  if (value && by) return catalogs[locale].messages['dashboards.titleByDimension']
    .replace(/\{(measure|dimension)\}/g, (_placeholder, key) => key === 'measure' ? value : by)
  return value || by || (viz.kind === 'scatter' ? select.map((entry) => fieldLabel(entry.key)).filter(Boolean).join(' · ') : undefined) || undefined
}
