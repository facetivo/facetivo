// A line of text a drawing carries — a title, a header — can be written once or once per language.
//
// Written once it is a string, and everybody reads it: a fence is often a note to oneself, and
// asking for a language map there would be ceremony. Written per language it is a map keyed by the
// same tags the interface uses, because a dashboard panel is read by whoever opens it and its
// header should be in the language they read.
//
// The two spellings are one type and one reader, not two: a title and a panel's own label answer
// the same question, so they are resolved the same way.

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

function matchTag(value: Record<string, string>, tag: string): string | undefined {
  for (const [key, text] of Object.entries(value)) {
    if (key.toLowerCase().trim() !== tag) continue
    const trimmed = text.trim()
    if (trimmed) return trimmed
  }
  return undefined
}
