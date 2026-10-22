// A line of text a drawing carries — a title, a header — can be written once or once per language.
//
// Written once it is a string, and everybody reads it: a fence is often a note to oneself, and
// asking for a language map there would be ceremony. Written per language it is a map keyed by the
// same tags the interface uses, because a dashboard panel is read by whoever opens it and its
// header should be in the language they read.
//
// The two spellings are one type and one reader, not two: a title and a panel's own label answer
// the same question, so they are resolved the same way.

/** A string, or one string per language tag: `Revenue` or `{en: Revenue, zh: 收入}`. */
export type Localized = string | Record<string, string>

/**
 * The text a reader of `locale` sees.
 *
 * Their language first, then the language the dataset says its content is written in, then the
 * first one anybody wrote. The last fallback is deliberate: a header in a language the reader does
 * not read is still more use than a column called `ordered_on`, and an empty header is no use at
 * all.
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

function matchTag(value: Record<string, string>, tag: string): string | undefined {
  for (const [key, text] of Object.entries(value)) {
    if (key.toLowerCase().trim() !== tag) continue
    const trimmed = text.trim()
    if (trimmed) return trimmed
  }
  return undefined
}

/**
 * The key one `select` entry is carried under.
 *
 * Mirrors the resolver's rule, because a drawing has to name the same thing the answer does: the
 * key the question wrote, then the older spelling of that field, then — for a column of the
 * dataset — the column's own name. Undefined means the entry named itself nowhere, which the server
 * refuses; a drawing does not guess in its place.
 */
export function selectionKey(one: unknown): string | undefined {
  if (!isObject(one)) return undefined
  const key = text(one.key)
  if (key) return key
  const older = text(one.as)
  if (older) return older
  const expr = one.expr
  if (isObject(expr) && expr.kind === 'column' && !text(expr.from)) return text(expr.name)
  return undefined
}

/** Every key a question's answer carries, in order, skipping the entries that named none. */
export function selectionKeys(question: Record<string, unknown>): string[] {
  const select = question.select
  if (!Array.isArray(select)) return []
  return select.map(selectionKey).filter((key): key is string => key !== undefined)
}

/**
 * Which dataset column or measure a key came from, so its display name can be looked up: a plain
 * column reference says so, and anything computed (`sum(amount)`, a literal, a band) came from
 * nothing the dataset named.
 */
export function sourceOf(question: Record<string, unknown>, key: string): string | undefined {
  const select = question.select
  if (!Array.isArray(select)) return undefined
  const entry = select.find((one) => selectionKey(one) === key)
  if (!isObject(entry) || !isObject(entry.expr)) return undefined
  const expr = entry.expr
  if (expr.kind !== 'column' || text(expr.from)) return undefined
  return text(expr.name)
}

function text(value: unknown): string | undefined {
  return typeof value === 'string' ? value.trim() || undefined : undefined
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}
