// A ```chart fence is a mapping, and this is the one place that decides what a good one says.
//
// It is apart from the components on purpose: a chat reply, a document and a dashboard panel all
// read the same fence, and a second reader would be a second opinion about what a chart is.
// Nothing here touches the network or React — a spec is read, or it is not, and the reason is a
// sentence.
//
// One fence holds one panel on a line of its own, or a `row` of panels side by side. The grouping
// is declared, never inferred from widths: whether two answers belong on one line is a decision
// somebody made, not something a layout algorithm should guess.

import { parse as parseYaml } from 'yaml'
import type { Localized } from './text'

export type ChartKind = 'table' | 'number' | 'line' | 'bar'

export interface ChartViz {
  kind: ChartKind
  /** The key read along the bottom. Required by a line or a bar. */
  x?: string
  /** The key read as the value. Required by a line or a bar. */
  y?: string
}

/** One answer, drawn. It is a card: its own question, its own header, its own refresh. */
export interface ChartPanel {
  /**
   * The question, as SQL. A panel is a statement and how to draw its answer: the statement names its
   * own dataset, so there is no second field saying which one, and no tree to keep in step with it.
   */
  sql: string
  /**
   * The language a label that has no line in the reader's own falls back to.
   *
   * A panel is text somebody wrote, so it has no dataset to inherit a default from; without this the
   * fallback is `en`, and a panel written in one language prints that language to everybody.
   */
  defaultLocale?: string
  viz: ChartViz
  /** Headers keyed by SQL answer columns; missing labels use keys, not dataset names. */
  labels?: Record<string, Localized>
  /**
   * What the panel is called. A reply has a title already — the sentence above the fence — so
   * this is left out there; a dashboard panel has nothing above it, so this is its name.
   */
  title?: Localized
  /** How many shares of its row the panel takes. Only a panel in a row has one. */
  span?: number
}

export interface ChartSpec {
  /**
   * One panel is a block on its own line; several are a row. The shape is the same either way,
   * because "how many cards" and "how they are grouped" are the same question.
   */
  panels: ChartPanel[]
}

export type ChartParse = { ok: true; spec: ChartSpec } | { ok: false; problem: string }

const KINDS: ChartKind[] = ['table', 'number', 'line', 'bar']

export function parseChartSpec(source: string): ChartParse {
  let value: unknown
  try {
    // YAML, which is also JSON: a model writes JSON because it is unambiguous, and a person
    // editing a page writes YAML because braces and quotes are not a way to take notes. One
    // reader, one shape, two spellings — and the schema is core, so `2026-01-01` stays a string
    // and `yes` stays a word.
    value = parseYaml(source)
  } catch (error) {
    // A fence still being streamed is half a mapping; the caller shows it as code rather than as a
    // broken chart, so this message is only seen when the fence is finished.
    return { ok: false, problem: describeSyntax(error) }
  }
  if (!isObject(value)) {
    return { ok: false, problem: 'a spec is a mapping: a SQL statement and how to draw its answer' }
  }

  if (value.row !== undefined) return parseRow(value.row)
  const only = parsePanel(value, false, '')
  if ('problem' in only) return { ok: false, problem: only.problem }
  return { ok: true, spec: { panels: [only.panel] } }
}

function parseRow(value: unknown): ChartParse {
  if (!Array.isArray(value)) {
    return { ok: false, problem: '`row` is a list of panels, side by side' }
  }
  if (value.length === 0) return { ok: false, problem: 'a row needs at least one panel' }

  const panels: ChartPanel[] = []
  for (const [at, entry] of value.entries()) {
    // Numbered, because a row is written as a list and "the second one" is how somebody finds the
    // panel a message is about.
    const read = parsePanel(entry, true, `panel ${at + 1}: `)
    if ('problem' in read) return { ok: false, problem: read.problem }
    panels.push(read.panel)
  }
  return { ok: true, spec: { panels } }
}

function parsePanel(
  value: unknown,
  inRow: boolean,
  where: string,
): { panel: ChartPanel } | { problem: string } {
  if (!isObject(value)) return { problem: `${where}a panel is a JSON object` }

  const sql = value.sql
  if (typeof sql !== 'string' || sql.trim() === '') {
    return { problem: `${where}\`sql\` is the statement to ask, over a dataset by slug` }
  }

  // Validate config shape here; ChartCard checks columns and numeric values against the answer.
  const viz = readViz(value.viz, where)
  if ('problem' in viz) return { problem: viz.problem }

  const locale = readLocale(value.defaultLocale, where)
  if ('problem' in locale) return { problem: locale.problem }

  const labels = readLabels(value.labels, where)
  if ('problem' in labels) return { problem: labels.problem }

  const title = readTitle(value.title, where)
  if ('problem' in title) return { problem: title.problem }

  const span = readSpan(value.span, inRow, where)
  if ('problem' in span) return { problem: span.problem }

  return {
    panel: {
      sql: sql.trim(),
      defaultLocale: locale.defaultLocale,
      viz: viz.viz,
      labels: labels.labels,
      title: title.text,
      span: span.span,
    },
  }
}

// readLocale is the language this panel falls back to when its labels have no line in the reader's.
//
// It is the panel's own fact, not the dataset's: a statement read here names no dataset at parse time,
// so the only default it can have is one it says itself.
function readLocale(value: unknown, where: string): { defaultLocale?: string } | { problem: string } {
  if (value === undefined) return {}
  if (typeof value !== 'string' || !TAG.test(value.trim())) {
    return { problem: `${where}defaultLocale is a language tag: en, zh or zh-CN` }
  }
  return { defaultLocale: value.trim() }
}

// Left out is a table: the answer a number arrived in, before anybody decided how to draw it.
function readViz(
  value: unknown,
  where: string,
): { viz: ChartViz } | { problem: string } {
  if (value === undefined) return { viz: { kind: 'table' } }
  if (!isObject(value)) return { problem: `${where}\`viz\` is an object, or left out for a table` }

  const kind = value.type
  if (kind !== undefined && (typeof kind !== 'string' || !KINDS.includes(kind as ChartKind))) {
    return { problem: `${where}\`viz.type\` is one of ${KINDS.join(', ')}` }
  }
  const chart = (kind ?? 'table') as ChartKind

  const x = readKey(value.x)
  if ('problem' in x) return { problem: `${where}\`viz.x\` ${x.problem}` }
  const y = readKey(value.y)
  if ('problem' in y) return { problem: `${where}\`viz.y\` ${y.problem}` }

  if ((chart === 'line' || chart === 'bar') && (!x.name || !y.name)) {
    return {
      problem: `${where}a line or a bar needs \`viz.x\` and \`viz.y\`: which key is the axis, which is the value`,
    }
  }
  return { viz: { kind: chart, x: x.name, y: y.name } }
}

// Check viz key types here; the answer determines whether columns exist.
function readKey(value: unknown): { name?: string } | { problem: string } {
  if (value === undefined) return {}
  if (typeof value !== 'string') return { problem: 'is a column key in the SQL answer, as a string' }
  return { name: value }
}

// Validate label types uniformly, without checking answer column names ahead of execution.
function readLabels(
  value: unknown,
  where: string,
): { labels?: Record<string, Localized> } | { problem: string } {
  if (value === undefined) return {}
  if (!isObject(value)) {
    return {
      problem: `${where}\`labels\` maps a column key in the SQL answer to the text printed over it`,
    }
  }

  const labels: Record<string, Localized> = {}
  for (const [key, raw] of Object.entries(value)) {
    const text = readLocalized(raw, `\`labels.${key}\``, where)
    if ('problem' in text) return { problem: text.problem }
    if (text.text !== undefined) labels[key] = text.text
  }
  return Object.keys(labels).length > 0 ? { labels } : {}
}

// The tag a language map is keyed by: the same tags the interface uses, which are the interface's
// business rather than this parser's — a fence may name a language this build has no catalogue for,
// and it is read by whoever does.
const TAG = /^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$/

function readLocalized(
  value: unknown,
  name: string,
  where: string,
): { text?: Localized } | { problem: string } {
  if (typeof value === 'string') return { text: value.trim() || undefined }
  if (!isObject(value)) {
    return { problem: `${where}${name} is a line of text, or one per language` }
  }

  const byLanguage: Record<string, string> = {}
  for (const [tag, raw] of Object.entries(value)) {
    if (!TAG.test(tag)) {
      return { problem: `${where}${name}: ${tag} is not a language tag — write en, zh or zh-CN` }
    }
    if (typeof raw !== 'string') {
      return { problem: `${where}${name}.${tag} is a line of text` }
    }
    const text = raw.trim()
    if (text) byLanguage[tag] = text
  }
  return Object.keys(byLanguage).length > 0 ? { text: byLanguage } : {}
}

function readTitle(value: unknown, where: string): { text?: Localized } | { problem: string } {
  if (value === undefined) return {}
  const text = readLocalized(value, '`title`', where)
  if ('problem' in text) return text
  return { text: text.text }
}

// A share of a row, not a column of a page: two panels at 2 and 1 split their line two to one, and
// a panel on a line of its own takes the whole line without saying anything.
function readSpan(
  value: unknown,
  inRow: boolean,
  where: string,
): { span?: number } | { problem: string } {
  if (value === undefined) return {}
  if (!inRow) {
    return {
      problem: `${where}\`span\` is how much of a row a panel takes, so it belongs inside \`row\``,
    }
  }
  if (typeof value !== 'number' || !Number.isInteger(value) || value < 1 || value > 12) {
    return { problem: `${where}\`span\` is how many shares of the row the panel takes, 1 to 12` }
  }
  return { span: value }
}

// The parser reports where it stopped and then draws the offending line; the reason is the first
// line, and the position is what an editor needs to be useful.
function describeSyntax(error: unknown): string {
  if (!(error instanceof Error)) return 'not a mapping'
  const at = (error as { linePos?: { line: number; col: number }[] }).linePos?.[0]
  // The parser ends its first line with the same position it just gave us, so it is said once.
  const reason = error.message.split('\n')[0].replace(/\s+at line \d+, column \d+:$/, '')
  return at ? `line ${at.line}, column ${at.col}: ${reason}` : reason
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}
