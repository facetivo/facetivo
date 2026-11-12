// An inline tag says a thing sits here: `[[img:<id>]]` where a picture goes. The doubled bracket is
// what keeps ordinary text — `[1]` in a paragraph — out of the way, and what leaves room for the
// next tag: anything with an address that belongs inside a sentence.
export const INLINE_TAG = /\[\[([a-z]+):([^\]]+)\]\]/g

export interface InlineTag {
  tag: string
  value: string
  start: number
  end: number
}

export function inlineTags(text: string): InlineTag[] {
  const found: InlineTag[] = []
  for (const match of text.matchAll(INLINE_TAG)) {
    const start = match.index ?? 0
    found.push({ tag: match[1], value: match[2], start, end: start + match[0].length })
  }
  return found
}

export const PICTURE_TAG = 'img'
