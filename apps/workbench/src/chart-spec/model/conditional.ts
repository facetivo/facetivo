// Conditional formatting: a rule turns a column of numbers into something read at a glance — a bar
// for how big, a colour for where in the range, an icon for which side of a line.
//
// Everything here is arithmetic over the rows already on the page. Nothing is asked again, and a
// rule never changes a value, only how its cell looks.

import type { ConditionalIcon, PanelConditional, PanelTone } from '@console/types'

/** How one cell looks under its column's rule. Every field is optional: no rule, no change. */
export interface CellLook {
  /** Width of the bar behind the number, 0–1. */
  bar?: number
  /** Whether a negative bar grows leftwards from a centre line. */
  negative?: boolean
  /** Where in the colour scale the value sits, 0–1. */
  scale?: number
  icon?: ConditionalIcon
  tone?: PanelTone
  /** An author's colour, already checked to be readable. */
  color?: string
  /** The colour the value itself is written in, when the rule colours the ink rather than the cell. */
  ink?: string
  /** A positive value also carries a leading +. */
  plus?: boolean
}

/** A value as a number, or nothing. A blank is a blank, not a zero. */
export function numeric(value: unknown): number | null {
  if (value === null || value === undefined || value === '' || typeof value === 'boolean') return null
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : null
}

/** The rule for a column, when there is one. One rule per column; the first one written wins. */
export function ruleFor(rules: PanelConditional[] | undefined, key: string): PanelConditional | undefined {
  return rules?.find((one) => one.field === key)
}

/**
 * How every cell of one column looks, in row order.
 *
 * A bar is measured against the largest magnitude in the column, so the longest bar is the biggest
 * number and a column of zeros draws no bars at all. A scale runs from the column's smallest to its
 * largest value unless the rule fixes either end; a column of one value sits in the middle.
 */
export function lookColumn(values: unknown[], rule: PanelConditional | undefined): CellLook[] {
  if (!rule) return values.map(() => ({}))
  const numbers = values.map(numeric)
  const present = numbers.filter((one): one is number => one !== null)

  if (rule.mode === 'bar') {
    const largest = present.reduce((high, one) => Math.max(high, Math.abs(one)), 0)
    const color = readable(rule.color)
    return numbers.map((one) => {
      if (one === null || largest === 0) return {}
      return {
        bar: Math.abs(one) / largest,
        negative: one < 0,
        tone: rule.tone ?? 'accent',
        ...(color ? { color } : {}),
      }
    })
  }

  if (rule.mode === 'scale') {
    const fixedLow = numeric(rule.min)
    const fixedHigh = numeric(rule.max)
    const low = fixedLow ?? (present.length ? Math.min(...present) : 0)
    const high = fixedHigh ?? (present.length ? Math.max(...present) : 0)
    return numbers.map((one) => {
      if (one === null) return {}
      if (high === low) return { scale: 0.5 }
      return { scale: Math.min(1, Math.max(0, (one - low) / (high - low))) }
    })
  }

  // A sign rule writes the value in a colour by which side of zero it is on; it changes no cell's
  // background, so a column of prices reads as prices with their signs, not as a heat map.
  if (rule.mode === 'sign') {
    return numbers.map((one) => {
      if (one === null || one === 0) return {}
      const positive = one > 0
      const tone = positive ? (rule.positiveTone ?? 'success') : (rule.negativeTone ?? 'danger')
      const custom = readable(positive ? rule.positiveColor : rule.negativeColor)
      return {
        ink: custom ?? `rgb(var(--wb-tone-${tone}))`,
        ...(positive && rule.plus ? { plus: true } : {}),
      }
    })
  }

  return numbers.map((one, at) => {
    const matched = (rule.rules ?? []).find((candidate) => meets(one ?? values[at], candidate.op, candidate.value))
    if (!matched) return {}
    const color = readable(matched.color)
    return {
      icon: matched.icon,
      tone: matched.tone ?? toneOfIcon(matched.icon),
      ...(color ? { color } : {}),
    }
  })
}

/** The ink and the sign one value takes from a sign rule, for a figure drawn outside a table. */
export function signLook(value: unknown, rule: PanelConditional | undefined): Pick<CellLook, 'ink' | 'plus'> {
  if (!rule || rule.mode !== 'sign') return {}
  return lookColumn([value], rule)[0] ?? {}
}

/** The tone an icon carries when its rule names none. */
export function toneOfIcon(icon: ConditionalIcon): PanelTone {
  switch (icon) {
    case 'up':
    case 'ok':
      return 'success'
    case 'down':
      return 'danger'
    case 'warn':
      return 'warning'
    default:
      return 'muted'
  }
}

/** Whether a value meets one comparison. Numbers compare as numbers, anything else as text. */
export function meets(value: unknown, op: string, against: string): boolean {
  if (value === null || value === undefined || value === '') return false
  const left = numeric(value)
  const right = numeric(against)
  if (left !== null && right !== null) {
    switch (op) {
      case 'eq':
        return left === right
      case 'ne':
        return left !== right
      case 'gt':
        return left > right
      case 'gte':
        return left >= right
      case 'lt':
        return left < right
      case 'lte':
        return left <= right
    }
    return false
  }
  const text = String(value)
  switch (op) {
    case 'eq':
      return text === against
    case 'ne':
      return text !== against
  }
  return false
}

/** A colour written `#rgb` or `#rrggbb`, as its three channels. */
export function channels(hex: string): [number, number, number] | null {
  const match = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(hex.trim())
  if (!match) return null
  const body = match[1].length === 3 ? match[1].replace(/./g, (one) => one + one) : match[1]
  return [0, 2, 4].map((at) => parseInt(body.slice(at, at + 2), 16)) as [number, number, number]
}

function luminance([r, g, b]: [number, number, number]): number {
  const linear = (channel: number) => {
    const value = channel / 255
    return value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
  }
  return 0.2126 * linear(r) + 0.7152 * linear(g) + 0.0722 * linear(b)
}

/** WCAG contrast between two colours, 1–21. */
export function contrast(one: string, two: string): number {
  const a = channels(one)
  const b = channels(two)
  if (!a || !b) return 1
  const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (light + 0.05) / (dark + 0.05)
}

/** The two surfaces a card is drawn on: the light page and the dark one. */
const SURFACES = ['#ffffff', '#212121']

/**
 * An author's colour, if it can be seen on both pages. A graphic needs 3:1 against what is behind
 * it; a colour that only works in one theme is half a colour, and the rule's tone is used instead.
 */
export function readable(color: string | undefined): string | undefined {
  if (!color || !channels(color)) return undefined
  const normalized = color.startsWith('#') ? color : `#${color}`
  return SURFACES.every((surface) => contrast(normalized, surface) >= 3) ? normalized : undefined
}
