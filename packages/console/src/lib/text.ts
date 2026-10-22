/**
 * The reader's view of a content map: exact interface language, then its base tag, then the
 * agent's default locale. This is the same rule the server uses when it copies a title, prompt and
 * name into a conversation.
 */
export function localizedText(
  values: Record<string, string> | undefined,
  defaultLocale: string,
  locale: string,
): string {
  const base = locale.split('-')[0]
  return values?.[locale] || values?.[base] || values?.[defaultLocale] || ''
}

export function localizedList(
  values: Record<string, string[]> | undefined,
  defaultLocale: string,
  locale: string,
): string[] {
  const base = locale.split('-')[0]
  const exact = values?.[locale]
  if (exact?.length) return exact
  const baseValues = values?.[base]
  if (baseValues?.length) return baseValues
  return values?.[defaultLocale] ?? []
}
