const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
// A 16-byte Base64URL value normally ends in A, Q, g or w. When it starts with
// punctuation, move that last letter to the front and mark the original symbol
// with a distinct ending. The two forms cannot resolve to the same code.
const SHORT_UUID = /^[A-Za-z0-9][A-Za-z0-9_-]{20}[AQgw]$/
const REMAPPED_UUID = /^([AQgw])([A-Za-z0-9_-]{20})([BC])$/
const resourceRoutes = new Set(['a', 'agents', 'c', 'connectors', 'dashboard', 'datasets', 'doc', 'external-tools', 'handbook'])

function isUUID(value: string) {
  return value.length === 36 && UUID.test(value)
}

export function shortWorkspaceID(value: string): string {
  if (!isUUID(value)) return value
  const hex = value.replaceAll('-', '')
  const bytes = Array.from({ length: 16 }, (_, index) => Number.parseInt(hex.slice(index * 2, index * 2 + 2), 16))
  const encoded = btoa(String.fromCharCode(...bytes)).replaceAll('+', '-').replaceAll('/', '_').slice(0, 22)
  const first = encoded[0]
  if (first !== '-' && first !== '_') return encoded
  return encoded[21] + encoded.slice(1, 21) + (first === '-' ? 'B' : 'C')
}

/** Only use on route parameters whose persistent IDs are UUIDs. */
export function workspaceRouteID(value: string): string
export function workspaceRouteID(value: string | undefined): string | undefined
export function workspaceRouteID(value: string | undefined): string | undefined {
  if (!value) return value
  if (isUUID(value)) return value.toLowerCase()
  if (value.length !== 22) return value
  const remapped = REMAPPED_UUID.exec(value)
  if (!remapped && !SHORT_UUID.test(value)) return value
  const encoded = remapped ? (remapped[3] === 'B' ? '-' : '_') + remapped[2] + remapped[1] : value
  const bytes = atob(encoded.replaceAll('-', '+').replaceAll('_', '/') + '==')
  const hex = Array.from(bytes, (byte) => byte.charCodeAt(0).toString(16).padStart(2, '0')).join('')
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}

function mapID(segment: string, map: (value: string) => string) {
  try {
    const value = decodeURIComponent(segment)
    const mapped = map(value)
    return mapped === value ? segment : mapped
  } catch {
    return segment
  }
}

function mapWorkspaceIDs(href: string, map: (value: string) => string) {
  const suffixStart = href.search(/[?#]/)
  const path = suffixStart < 0 ? href : href.slice(0, suffixStart)
  const parts = path.split('/')
  if (parts[0] !== '' || parts[1] !== 's' || !parts[2]) return href

  parts[2] = mapID(parts[2], map)
  if (parts[4] && resourceRoutes.has(parts[3])) parts[4] = mapID(parts[4], map)
  if (parts[3] === 'integrations' && parts[5]) parts[5] = mapID(parts[5], map)
  return parts.join('/') + (suffixStart < 0 ? '' : href.slice(suffixStart))
}

export function shortenWorkspaceURL(href: string): string {
  return mapWorkspaceIDs(href, shortWorkspaceID)
}

/** Analytics stores the same resource identities as storage and API requests. */
export function workspaceURLWithUUIDs(href: string): string {
  return mapWorkspaceIDs(href, workspaceRouteID)
}
