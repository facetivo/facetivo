import { adminApi } from './api'

/**
 * The zones a person may name, with the offset each one keeps right now.
 *
 * The list is the server's: the same zoneinfo database the statement writer resolves a name
 * against, so a suggestion is always a name that works. It is one request per session — a few
 * kilobytes — and a failure leaves an empty list, which the field treats as "no suggestions" and
 * falls back to plain typing.
 */
export type ZoneChoice = {
  /** The IANA name, which is what a statement is given and what the platform stores. */
  name: string
  /** The offset the zone keeps today, as `+08:00` — a reading of the name, not a second name. */
  offset: string
  /** The last segment of the name: what somebody types when they mean `Shanghai`. */
  city: string
}

let loading: Promise<ZoneChoice[]> | null = null

export function loadZones(): Promise<ZoneChoice[]> {
  loading ??= adminApi
    .timeZones()
    .then((answer) =>
      answer.items
        .map((zone) => ({ ...zone, city: zone.name.split('/').pop() ?? zone.name }))
        .sort((left, right) => left.name.localeCompare(right.name)),
    )
    .catch(() => {
      // A list that failed to arrive is not a list that does not exist: the next open tries again.
      loading = null
      return []
    })
  return loading
}

/** The offset a query spells, or null when the query is words rather than a clock. */
export function offsetQuery(text: string): string | null {
  const cleaned = text.trim().toUpperCase().replace(/^(UTC|GMT)\s*/, '')
  const match = /^([+-]?)(\d{1,2})(?::?(\d{2}))?$/.exec(cleaned)
  if (!match) return null
  const sign = match[1] === '-' ? '-' : '+'
  return `${sign}${match[2].padStart(2, '0')}:${(match[3] ?? '00').padStart(2, '0')}`
}

/**
 * The zones a query keeps. A number is read as an offset — somebody who types `8` or `+08:00` is
 * looking for the places that are eight hours ahead, not for a name with an 8 in it — and anything
 * else is matched against the whole name and against its last segment.
 */
export function matchZones(all: ZoneChoice[], query: string): ZoneChoice[] {
  const text = query.trim()
  if (text === '') return all
  const offset = offsetQuery(text)
  if (offset) {
    const onThatClock = all.filter((zone) => zone.offset === offset)
    if (onThatClock.length > 0) return onThatClock
  }
  const needle = text.toLowerCase()
  return all.filter(
    (zone) =>
      zone.name.toLowerCase().includes(needle) || zone.city.toLowerCase().includes(needle),
  )
}
