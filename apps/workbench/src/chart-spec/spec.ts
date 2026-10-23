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
import type { DatasetRange } from '@console/types'
import { selectionKeys, type Localized } from './text'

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
  /** The slug of the dataset the question is asked of. */
  dataset: string
  /** A `domain.Question` without its `from`: the dataset is named once, above. */
  question: Record<string, unknown>
  /**
   * The window the question is read over, when it is read over one.
   *
   * Beside the question and never inside it — the tree says what is asked, the window says which
   * slices of it are read — and only worth writing for a panel that will be looked at again: the
   * buckets a closed slice covers are kept, so tomorrow's reading costs one bucket, not the window.
   */
  range?: DatasetRange
  viz: ChartViz
  /**
   * What to print over a column, by the key the answer carries it under.
   *
   * A dataset column already has a display name, and a panel that uses it needs nothing here. This
   * is for the keys the dataset cannot name — a computed `sum(amount)`, a band, a literal — where
   * the alternative would be `revenue` or `expr_1` printed over a number.
   */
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
    return { ok: false, problem: 'a spec is a mapping: a dataset, a question and how to draw it' }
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

  const dataset = value.dataset
  if (typeof dataset !== 'string' || dataset.trim() === '') {
    return {
      problem: `${where}\`dataset\` is the slug of a dataset, as \`dataset_list\` returned it`,
    }
  }

  const question = value.question
  if (!isObject(question)) {
    return { problem: `${where}\`question\` is the question to ask, written as an object` }
  }

  // What the answer will carry, as far as the question says. A name is checked against these
  // rather than against the answer, because the fence is read before any database is asked
  // anything: a typo is a sentence now, not a card that fails to draw later.
  const keys = selectionKeys(question)

  const range = readRange(value.range, where)
  if ('problem' in range) return { problem: range.problem }

  const viz = readViz(value.viz, keys, where)
  if ('problem' in viz) return { problem: viz.problem }

  const labels = readLabels(value.labels, keys, where)
  if ('problem' in labels) return { problem: labels.problem }

  const title = readTitle(value.title, where)
  if ('problem' in title) return { problem: title.problem }

  const span = readSpan(value.span, inRow, where)
  if ('problem' in span) return { problem: span.problem }

  return {
    panel: {
      dataset: dataset.trim(),
      question,
      range: range.range,
      viz: viz.viz,
      labels: labels.labels,
      title: title.text,
      span: span.span,
    },
  }
}

// A window is two ends and, when the days are not UTC days, the zone they are cut in. It is checked
// here rather than at the request because a fence is read before anything is asked: a missing `to` is
// a sentence now, not a card that fails to draw later — and a `range` this reader did not know about
// would be dropped in silence, which is how a window becomes a full re-read nobody notices.
function readRange(value: unknown, where: string): { range?: DatasetRange } | { problem: string } {
  if (value === undefined) return {}
  if (!isObject(value)) {
    return { problem: `${where}\`range\` is an object: a \`from\`, a \`to\`, and a \`zone\` if the days are not UTC` }
  }
  for (const end of ['from', 'to'] as const) {
    const at = value[end]
    if (typeof at !== 'string' || at.trim() === '') {
      return { problem: `${where}\`range.${end}\` is a date or a moment` }
    }
  }
  const zone = value.zone
  if (zone !== undefined && (typeof zone !== 'string' || zone.trim() === '')) {
    return { problem: `${where}\`range.zone\` is an offset like +08:00, or a name like Asia/Shanghai` }
  }
  return {
    range: {
      from: (value.from as string).trim(),
      to: (value.to as string).trim(),
      zone: typeof zone === 'string' ? zone.trim() : undefined,
    },
  }
}

// Left out is a table: the answer a number arrived in, before anybody decided how to draw it.
function readViz(
  value: unknown,
  keys: string[],
  where: string,
): { viz: ChartViz } | { problem: string } {
  if (value === undefined) return { viz: { kind: 'table' } }
  if (!isObject(value)) return { problem: `${where}\`viz\` is an object, or left out for a table` }

  const kind = value.type
  if (kind !== undefined && (typeof kind !== 'string' || !KINDS.includes(kind as ChartKind))) {
    return { problem: `${where}\`viz.type\` is one of ${KINDS.join(', ')}` }
  }
  const chart = (kind ?? 'table') as ChartKind

  const x = readKey(value.x, keys)
  if ('problem' in x) return { problem: `${where}\`viz.x\` ${x.problem}` }
  const y = readKey(value.y, keys)
  if ('problem' in y) return { problem: `${where}\`viz.y\` ${y.problem}` }

  if ((chart === 'line' || chart === 'bar') && (!x.name || !y.name)) {
    return {
      problem: `${where}a line or a bar needs \`viz.x\` and \`viz.y\`: which key is the axis, which is the value`,
    }
  }
  return { viz: { kind: chart, x: x.name, y: y.name } }
}

// A drawing names a key, not a column: what it reads has to be one of the things the answer carries,
// which is what `select[i].key` says.
function readKey(value: unknown, keys: string[]): { name?: string } | { problem: string } {
  if (value === undefined) return {}
  if (typeof value !== 'string') return { problem: 'is the key of a selection, as a string' }
  if (keys.length > 0 && !keys.includes(value)) {
    return { problem: `is not a key in \`select\`: ${keys.join(', ')}` }
  }
  return { name: value }
}

// One header per key the dataset cannot name itself. The keys are checked against the question, so
// a label for something the answer does not carry is a sentence rather than a line nobody sees.
function readLabels(
  value: unknown,
  keys: string[],
  where: string,
): { labels?: Record<string, Localized> } | { problem: string } {
  if (value === undefined) return {}
  if (!isObject(value)) {
    return {
      problem: `${where}\`labels\` maps a key in \`select\` to the text printed over it`,
    }
  }

  const labels: Record<string, Localized> = {}
  for (const [key, raw] of Object.entries(value)) {
    if (keys.length > 0 && !keys.includes(key)) {
      return {
        problem: `${where}\`labels.${key}\` is not a key in \`select\`: ${keys.join(', ')}`,
      }
    }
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
