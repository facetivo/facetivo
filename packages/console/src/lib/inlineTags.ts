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

// FNV-1a: four lines, no dependency. The digits are not a number anybody reads — they are a name for
// something that has an unreadable one.
function hashOf(value: string): number {
  let hash = 0x811c9dc5
  for (let at = 0; at < value.length; at += 1) {
    hash ^= value.charCodeAt(at)
    hash = Math.imul(hash, 0x01000193)
  }
  return hash >>> 0
}

/** What a tag looks like in a sentence: eight hex characters, the same eight every time. */
export function tagLabel(value: string): string {
  return hashOf(value).toString(16).padStart(8, '0')
}

// Eight hues, far enough apart that two of them are told apart at a glance — a continuous 360 would
// let two pictures land three degrees apart and read as the same colour.
const HUES = [212, 262, 168, 32, 320, 190, 96, 280]

/** The hue a tag would have on its own. Two tags can hash into the same one; see `tagHues`. */
export function tagHue(value: string): number {
  return HUES[hashOf(value) % HUES.length]
}

/**
 * Hues for the tags of one message, none repeated.
 *
 * A hash alone leaves collisions — one in eight for a pair — and two identical pills beside each
 * other read as one picture shown twice rather than as two. A tag that collides moves to the next
 * hue; with eight of them a message would need nine pictures before repeating.
 */
export function tagHues(values: string[]): number[] {
  const used = new Set<number>()
  return values.map((value) => {
    const base = hashOf(value) % HUES.length
    for (let step = 0; step < HUES.length; step += 1) {
      const hue = HUES[(base + step) % HUES.length]
      if (!used.has(hue)) {
        used.add(hue)
        return hue
      }
    }
    return HUES[base]
  })
}
