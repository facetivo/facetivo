// A card's title bar can be given a fill and an ink of its own. The ink is chosen by the author; when
// they only chose a fill, it is chosen here so the title never disappears into its own background.

import type { CSSProperties } from 'react'
import type { PanelHeaderStyle } from '@console/types'

/** The RGB of a colour a browser wrote — `#rgb`, `#rrggbb` or `rgb(...)` — or nothing. */
export function channels(color: string): [number, number, number] | null {
  const text = color.trim()
  const hex = text.match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i)
  if (hex) {
    const digits = hex[1].length === 3 ? hex[1].split('').map((one) => one + one).join('') : hex[1]
    return [0, 2, 4].map((at) => parseInt(digits.slice(at, at + 2), 16)) as [number, number, number]
  }
  const parts = text.match(/[\d.]+/g)
  if (parts && parts.length >= 3) {
    return [Number(parts[0]), Number(parts[1]), Number(parts[2])]
  }
  return null
}

/** Black or white, whichever survives the colour it is written on. */
export function inkOnColor(color: string): string {
  const rgb = channels(color)
  if (!rgb) return '#1f2937'
  const [r, g, b] = rgb
  const luminance = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255
  return luminance > 0.55 ? '#1f2937' : '#ffffff'
}

/** The ink a title bar reads in: its own choice first, otherwise the one its fill can carry. */
export function headerInk(header: PanelHeaderStyle | undefined): string | undefined {
  if (header?.text) return header.text
  if (header?.fill) return inkOnColor(header.fill)
  return undefined
}

/** The fills a title bar offers. The first is the page's own surface, which is "no fill". */
export const HEADER_FILLS = ['', '#f3f4f6', '#e0e7ff', '#dcfce7', '#fef3c7', '#fee2e2', '#1f2937'] as const

/** The inks a title bar offers, in the order the swatches read. */
export const HEADER_INKS = ['', '#111827', '#ffffff', '#1d4ed8', '#047857', '#b45309', '#b91c1c'] as const


/** The attributes a table's header row carries when an author gave it a fill. */
export function tableHeadProps(fill?: string): {
  'data-head-fill'?: string
  style?: CSSProperties
} {
  if (!fill) return {}
  return {
    'data-head-fill': '',
    style: {
      '--wb-table-head': fill,
      '--wb-table-head-ink': headerInk({ fill }),
    } as CSSProperties,
  }
}
