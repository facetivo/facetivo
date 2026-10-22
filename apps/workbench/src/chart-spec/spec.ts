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

export type ChartKind = 'table' | 'number' | 'line' | 'bar'

export interface ChartViz {
  kind: ChartKind
  /** The column read along the bottom. Required by a line or a bar. */
  x?: string
  /** The column read as the value. Required by a line or a bar. */
  y?: string
}

/** One answer, drawn. It is a card: its own question, its own header, its own refresh. */
export interface ChartPanel {
  /** The slug of the dataset the question is asked of. */
  dataset: string
  /** A `domain.Question` without its `from`: the dataset is named once, above. */
  question: Record<string, unknown>
  viz: ChartViz
  /**
   * What the panel is called. A reply has a title already — the sentence above the fence — so
   * this is left out there; a dashboard panel has nothing above it, so this is its name.
   */
  title?: string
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

  const viz = readViz(value.viz, where)
  if ('problem' in viz) return { problem: viz.problem }

  const title = readTitle(value.title, where)
  if ('problem' in title) return { problem: title.problem }

  const span = readSpan(value.span, inRow, where)
  if ('problem' in span) return { problem: span.problem }

  return {
    panel: { dataset: dataset.trim(), question, viz: viz.viz, title: title.text, span: span.span },
  }
}

// Left out is a table: the answer a number arrived in, before anybody decided how to draw it.
function readViz(value: unknown, where: string): { viz: ChartViz } | { problem: string } {
  if (value === undefined) return { viz: { kind: 'table' } }
  if (!isObject(value)) return { problem: `${where}\`viz\` is an object, or left out for a table` }

  const kind = value.type
  if (kind !== undefined && (typeof kind !== 'string' || !KINDS.includes(kind as ChartKind))) {
    return { problem: `${where}\`viz.type\` is one of ${KINDS.join(', ')}` }
  }
  const chart = (kind ?? 'table') as ChartKind

  const x = readName(value.x)
  if ('problem' in x) return { problem: `${where}\`viz.x\` ${x.problem}` }
  const y = readName(value.y)
  if ('problem' in y) return { problem: `${where}\`viz.y\` ${y.problem}` }

  if ((chart === 'line' || chart === 'bar') && (!x.name || !y.name)) {
    return {
      problem: `${where}a line or a bar needs \`viz.x\` and \`viz.y\`: which column is the axis, which is the value`,
    }
  }
  return { viz: { kind: chart, x: x.name, y: y.name } }
}

function readName(value: unknown): { name?: string } | { problem: string } {
  if (value === undefined) return {}
  if (typeof value !== 'string') return { problem: 'is the name of a column, as a string' }
  return { name: value }
}

function readTitle(value: unknown, where: string): { text?: string } | { problem: string } {
  if (value === undefined) return {}
  if (typeof value !== 'string') {
    return { problem: `${where}\`title\` is a line of text, or left out` }
  }
  return { text: value.trim() || undefined }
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
