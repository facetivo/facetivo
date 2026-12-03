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
import type {
  DatasetPanelQuestion,
  PanelCompare,
  PanelConditional,
  PanelFieldFormat,
  PanelHeaderStyle,
  PanelTextStyle,
  PanelReference,
  PanelTableStyle,
  PanelTotals,
} from '@console/types'
import type { Localized } from './text'

export type ChartKind =
  | 'table'
  | 'number'
  | 'line'
  | 'bar'
  | 'area'
  | 'pie'
  | 'sunburst'
  | 'funnel'
  | 'radar'
  | 'heatmap'
  | 'pivot'
  | 'waterfall'
  | 'sankey'
  | 'boxplot'
  | 'gauge'
  | 'scatter'
  | 'histogram'
  | 'divergingBar'
  | 'text'

/**
 * A picture's slots, named by the role they play rather than by the shape of one chart.
 *
 * Every kind reads a different set, and that is the whole point: an axis is what a line reads, a
 * path of levels is what a sunburst reads, and a bar may also be split by a second dimension. A
 * spec that named `x` and `y` for all of them would be a line chart's shape with holes in it.
 */
export interface ChartViz {
  kind: ChartKind
  /** What names a row: the axis of a line or a bar, the slice of a pie, the first level of a path. */
  x?: string
  /**
   * The levels below the first, outermost first. Only a hierarchy reads them — a sunburst has no
   * time axis and no single category, it has a path.
   */
  path?: string[]
  /**
   * A second dimension a bar is cut by: one bar per value of it, inside every category.
   *
   * Not the same thing as `series`, which is several numbers side by side. This is one number
   * seen under another dimension, and the answer arrives one row per (category, value).
   */
  split?: string
  /** How a split bar is drawn: beside each other, on top of each other, or each category to 100%. */
  stack?: 'grouped' | 'stacked' | 'percent'
  /**
   * The single number, as panels stored before a list existed spell it. Read when `series` is absent.
   */
  y?: string
  /**
   * The numbers, in the order they are drawn.
   *
   * An answer can carry several — revenue, orders, buyers — and drawing only the first is a
   * decision nobody made. Each entry names a key and, for a cartesian kind, which side its numbers
   * are read against.
   */
  series?: ChartSeries[]
  // ── What a dashboard panel adds to the drawing ──────────────────────────────────────────────
  // A fence never carries these: the parser reads the slots above and nothing else, so a reply
  // stays a picture of an answer, and a board stays the place where an author tunes one.
  /** How a table is drawn: density, stripes, borders, header, blanks, alignment. */
  style?: PanelTableStyle
  /** How each column of the answer writes its numbers, by the name the answer carries it under. */
  fields?: Record<string, PanelFieldFormat>
  /** Rules that make a column readable at a glance: bars, a colour scale, icons. */
  conditional?: PanelConditional[]
  /** Lines across a cartesian chart: a target, the average. */
  reference?: PanelReference[]
  /** A row under a table summing up what it shows. */
  totals?: PanelTotals
  /** How many bins a histogram cuts its values into. */
  bins?: number
  /** Year on year and period on period, computed from the panel's own question. */
  compare?: PanelCompare
  /** Write each bar's number on the bar. Absent is the picture without them. */
  showValues?: boolean
  /** The title bar's own colours, when the author gave it any. */
  header?: PanelHeaderStyle
  /** A text panel's body; it asks nothing. */
  text?: string
  textStyle?: PanelTextStyle
}

/** One drawn key: a column of the answer, and how it is read. */
export interface ChartSeries {
  key: string
  type: 'bar' | 'line'
  /** Which value axis the numbers are read against. Two axes is the whole reason this exists. */
  axis?: 'left' | 'right'
}

/** What a kind reads, and how much of it. One table, read by the parser and by the form. */
export interface ChartSlots {
  /** One value that names a row. */
  x: boolean
  /** A path of levels below `x`. */
  path: boolean
  /** A second dimension a bar is cut by. */
  split: boolean
  /** How many numbers the picture holds: none, exactly one, or as many as were named. */
  series: 0 | 1 | 'many'
  /** Whether stacking means anything here. */
  stack: boolean
}

export const SLOTS: Record<ChartKind, ChartSlots> = {
  table: { x: false, path: false, split: false, series: 0, stack: false },
  number: { x: false, path: false, split: false, series: 0, stack: false },
  line: { x: true, path: false, split: false, series: 'many', stack: false },
  bar: { x: true, path: false, split: true, series: 'many', stack: true },
  // An area is a line with the space under it filled, so it reads the same slots.
  area: { x: true, path: false, split: true, series: 'many', stack: true },
  // A pie is one cut of one number: no levels, nothing to stack, nothing to put on a second axis.
  pie: { x: true, path: false, split: false, series: 1, stack: false },
  // A funnel is one number falling away over one ordered dimension.
  funnel: { x: true, path: false, split: false, series: 1, stack: false },
  // A radar reads the axis as the things being compared, and each number as one closed shape.
  radar: { x: true, path: false, split: false, series: 'many', stack: false },
  // Two dimensions and one number is a grid; the same rows drawn as a flow is a sankey.
  heatmap: { x: true, path: false, split: true, series: 1, stack: false },
  sankey: { x: true, path: false, split: true, series: 1, stack: false },
  // A pivot is the same grid as a table with one dimension across the top, and it is the one drawing
  // where several numbers belong: each gets its own band of columns.
  pivot: { x: true, path: false, split: true, series: 'many', stack: false },
  // A waterfall is one number over one ordered axis, read as the steps between the values.
  waterfall: { x: true, path: false, split: false, series: 1, stack: false },
  // A box is the spread of one column inside each value of the axis.
  boxplot: { x: true, path: false, split: false, series: 1, stack: false },
  // A gauge is one number against a ceiling.
  gauge: { x: false, path: false, split: false, series: 1, stack: false },
  // A scatter reads one value against another: no category axis, no grouping, one point per row.
  scatter: { x: false, path: false, split: false, series: 'many', stack: false },
  // A sunburst is a path of levels and one number at the end of it.
  sunburst: { x: true, path: true, split: false, series: 1, stack: false },
  // A histogram is the spread of one column's raw values: no axis of its own, the bins are its axis.
  histogram: { x: false, path: false, split: false, series: 1, stack: false },
  // A diverging bar is one signed number per category, drawn either side of zero.
  divergingBar: { x: true, path: false, split: false, series: 1, stack: false },
  // A text panel has no slots: its body is written by the author, not read from an answer.
  text: { x: false, path: false, split: false, series: 0, stack: false },
}

/** What a number is written as. `short` is one of the units, not a second axis beside it. */
export type PanelUnit =
  | 'none'
  | 'short'
  | 'currency'
  | 'percent'
  | 'bytes'
  | 'duration'
  | 'scientific'

/**
 * How a panel — or one column of it — writes its numbers down. Absent is plain, unscaled, two
 * decimals. `prefix`, `suffix` and `percentScale` only ever come from a column's own format.
 */
export interface PanelFormat {
  unit?: PanelUnit
  /** ISO 4217, read only when unit is currency. */
  currency?: string
  /** Which base a size counts in: 1024 steps or 1000. Read only when unit is bytes. */
  bytesMode?: 'binary' | 'decimal'
  decimals?: number
  prefix?: string
  suffix?: string
  /** `ratio` multiplies by a hundred before writing `%`; `value` writes the number as it is. */
  percentScale?: 'value' | 'ratio'
  /** Where this column sits in its cell; a column's own choice wins over the table's. */
  align?: 'left' | 'center' | 'right'
  /** `plus` writes a leading + on a positive number; the default leaves it bare. */
  sign?: 'auto' | 'plus'
  /** What a zero reads as: the digit, a dash, or nothing. */
  zero?: 'zero' | 'dash' | 'blank'
  /** How a negative number is written: a minus sign, or the accounting parentheses. */
  negative?: 'minus' | 'parentheses'
}

/** Rows written into the fence itself: the answer a call already handed over. */
export interface ChartData {
  columns: string[]
  rows: unknown[][]
}

/** One answer, drawn. It is a card: its own statement, its own header, its own refresh. */
export interface ChartPanel {
  /**
   * The statement, naming its datasets by slug in FROM.
   *
   * A panel carries exactly one of `data`, `objectId` and this: a statement is what a model writes
   * when nobody has read the numbers yet, or when the page re-reads by design. Several datasets on
   * one panel is an ordinary join somebody wrote, not a special kind of panel.
   */
  sql?: string
  domainId?: string
  /**
   * The dataset a panel asks, when it asks through the semantic layer instead of writing a statement.
   *
   * `question` is the tree its fields and measures compile to, and `dataset` is its root — the same
   * shape a `domain.Question` has minus its `from`. A dashboard panel may be either; a fence never is.
   */
  dataset?: string
  question?: DatasetPanelQuestion
  /**
   * An object holding the answer, by its id.
   *
   * The rows were read once and put away, so drawing this panel is a read rather than a query —
   * which is what keeps a reply from asking a warehouse again every time somebody scrolls past it.
   * A panel carries this or `sql`, never both, and there is no falling back from one to the other:
   * an id that is gone is an error, because a snapshot that quietly becomes today's number is worse
   * than a panel that says it could not read what it was drawn from.
   */
  objectId?: string
  /**
   * The rows themselves, written into the fence.
   *
   * This is what a reply should use when the answer is already in its hand: the call that produced
   * it is a few lines up, so drawing it is neither a query nor a read — the fence carries the
   * numbers, and it still means what it says when somebody pastes it somewhere else. Storing is for
   * what is too big to write down or has to outlive the reply; a statement is for numbers nobody
   * has read yet.
   *
   * A cell is whatever the answer had: a number, a string, null. The names in `columns` are what
   * `viz` and `labels` refer to.
   */
  data?: ChartData
  viz: ChartViz
  /**
   * What to print over a column, by the name the answer carries it under.
   *
   * The alternative is `sum_amount` printed over a number, so a panel that knows better says so
   * here. The names a statement gives its columns are the only ones a label can be keyed by, which
   * is why a label for something the answer does not carry is a font nobody sees rather than an
   * error: the statement is read, not predicted.
   */
  labels?: Record<string, Localized>
  /** How this panel writes its numbers down. Absent is plain, unscaled, two decimals. */
  format?: PanelFormat
  /**
   * What the panel is called. A dashboard panel has nothing above it, so this is its name; a reply
   * has a sentence above the fence and writes one anyway, because the title is what the conversation
   * keeps of a chart once the rows are dropped from what the model is shown.
   */
  title?: Localized
  /** How many shares of its row the panel takes. Only a panel in a row has one. */
  span?: number
  /**
   * The language a label with no match of the reader's own falls back to.
   *
   * A panel is written once and read by a team: `en` is the default, and a panel that was written
   * for another language says so rather than printing whichever label happened to be first.
   */
  defaultLocale?: string
  /** The IANA zone the panel's buckets and time filter boundaries are read in. */
  timezone?: string
}

export interface ChartSpec {
  /**
   * One panel is a block on its own line; several are a row. The shape is the same either way,
   * because "how many cards" and "how they are grouped" are the same question.
   */
  panels: ChartPanel[]
}

export type ChartParse = { ok: true; spec: ChartSpec } | { ok: false; problem: string }

const KINDS: ChartKind[] = [
  'table',
  'number',
  'line',
  'bar',
  'area',
  'pie',
  'sunburst',
  'funnel',
  'radar',
  'heatmap',
  'pivot',
  'waterfall',
  'sankey',
  'boxplot',
  'gauge',
  'scatter',
]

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
    return { ok: false, problem: 'a spec is a mapping: a statement and how to draw it' }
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

  // A panel draws rows it was handed, an answer that was put away, or a statement — exactly one.
  // Two would leave which one is on screen to be decided by whether a row still exists, and that is
  // how a settled figure quietly becomes today's figure.
  const objectId = typeof value.objectId === 'string' ? value.objectId.trim() : ''
  const sql = typeof value.sql === 'string' ? value.sql.trim() : ''
  if (value.domainId !== undefined && typeof value.domainId !== 'string') {
    return { problem: `${where}\`domainId\` is a data domain ID` }
  }
  const domainId = typeof value.domainId === 'string' ? value.domainId.trim() : ''
  if (domainId && !sql) {
    return { problem: `${where}\`domainId\` applies to panels with SQL` }
  }
  const data = readData(value.data, where)
  if ('problem' in data) return { problem: data.problem }
  const given = [Boolean(data.data), objectId !== '', sql !== ''].filter(Boolean).length
  if (given > 1) {
    return {
      problem: `${where}a panel draws its own rows, a stored answer, or a statement — one of the three`,
    }
  }
  if (given === 0) {
    return {
      problem: `${where}a panel needs \`data\`, the \`objectId\` of a stored answer, or \`sql\``,
    }
  }

  // A drawing names a key, and the keys are what the statement selects — read when the answer
  // arrives, not here. A fence is parsed before any database is asked anything, so a name the
  // statement does not carry is a card that says so rather than a panel that refuses to open.
  const viz = readViz(value.viz, where)
  if ('problem' in viz) return { problem: viz.problem }

  const labels = readLabels(value.labels, where)
  if ('problem' in labels) return { problem: labels.problem }

  const format = readFormat(value.format, where)
  if ('problem' in format) return { problem: format.problem }

  const title = readTitle(value.title, where)
  if ('problem' in title) return { problem: title.problem }

  const span = readSpan(value.span, inRow, where)
  if ('problem' in span) return { problem: span.problem }

  const locale = readDefaultLocale(value.defaultLocale, where)
  if ('problem' in locale) return { problem: locale.problem }

  return {
    panel: {
      sql: sql || undefined,
      ...(domainId ? { domainId } : {}),
      objectId: objectId || undefined,
      data: data.data,
      viz: viz.viz,
      labels: labels.labels,
      format: format.format,
      title: title.text,
      span: span.span,
      defaultLocale: locale.locale,
    },
  }
}

// The rows a panel was handed, checked for being rows at all. A cell is not inspected: what a cell
// may be is whatever the answer carried, and the drawing is where a cell that cannot be drawn says
// so — for one column, not for the whole panel.
function readData(value: unknown, where: string): { data?: ChartData } | { problem: string } {
  if (value === undefined) return {}
  if (!isObject(value)) {
    return { problem: `${where}\`data\` is \`{ columns: [...], rows: [[...]] }\`` }
  }
  const columns = value.columns
  if (!Array.isArray(columns) || columns.length === 0 ||
    !columns.every((name) => typeof name === 'string')) {
    return { problem: `${where}\`data.columns\` is a list of the names the rows are keyed by` }
  }
  const rows = value.rows
  if (!Array.isArray(rows) || !rows.every((row) => Array.isArray(row))) {
    return { problem: `${where}\`data.rows\` is a list of rows, each one a list of cells` }
  }
  return { data: { columns: columns as string[], rows: rows as unknown[][] } }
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
  const rule = SLOTS[chart]

  // A slot a kind does not read is refused rather than ignored: a pie with a `series` list is a line
  // chart's shape wearing a pie's name, and it would draw the first number and say nothing about the
  // rest.
  const written = ['x', 'y', 'path', 'split', 'stack', 'series'].filter(
    (name) => value[name] !== undefined,
  )
  const unread = written.find((name) => !allows(name, rule))
  if (unread !== undefined) {
    return { problem: `${where}a ${chart} reads no \`viz.${unread}\`` }
  }

  const x = readKey(value.x)
  if ('problem' in x) return { problem: `${where}\`viz.x\` ${x.problem}` }
  const y = readKey(value.y)
  if ('problem' in y) return { problem: `${where}\`viz.y\` ${y.problem}` }

  const path = readPath(value.path, x.name, where)
  if ('problem' in path) return { problem: path.problem }

  const split = readKey(value.split)
  if ('problem' in split) return { problem: `${where}\`viz.split\` ${split.problem}` }
  if (split.name && split.name === x.name) {
    return { problem: `${where}\`viz.split\` is the same key as \`viz.x\`; splitting by the axis is nothing` }
  }

  const stack = value.stack
  if (stack !== undefined && stack !== 'grouped' && stack !== 'stacked' && stack !== 'percent') {
    return { problem: `${where}\`viz.stack\` is \`grouped\`, \`stacked\` or \`percent\`` }
  }

  const series = readSeries(value.series, x.name, where)
  if ('problem' in series) return { problem: series.problem }
  // One number, or none, unless the kind reads a list. `y` is the older way of naming the one.
  const implicitType = chart === 'line' || chart === 'area' ? 'line' as const : 'bar' as const
  const numbers = series.list ?? (y.name ? [{ key: y.name, type: implicitType, axis: 'left' as const }] : undefined)
  if (rule.series === 1 && (!numbers || numbers.length !== 1)) {
    return { problem: `${where}a ${chart} draws exactly one number: name it in \`viz.y\` or \`viz.series\`` }
  }
  if (rule.series === 'many' && !numbers) {
    return { problem: `${where}a ${chart} needs \`viz.y\` or \`viz.series\`: which key is the value` }
  }
  if (rule.x && !x.name) {
    return { problem: `${where}a ${chart} needs \`viz.x\`: which key names a row` }
  }
  // A split cuts one number by a dimension; two numbers cut the same way is two pictures.
  if (split.name && numbers && numbers.length > 1) {
    return { problem: `${where}a split bar draws one number: \`viz.split\` and one \`series\`` }
  }
  if (rule.path && !path.list) {
    return { problem: `${where}a ${chart} needs \`viz.path\`: the levels below the first` }
  }

  return {
    viz: {
      kind: chart,
      x: x.name,
      path: path.list,
      split: split.name,
      stack: stack as ChartViz['stack'],
      series: numbers,
    },
  }
}

// Which slots a kind reads. `y` is the older single-value spelling of `series`, so it is allowed
// wherever a list of numbers is.
function allows(name: string, rule: ChartSlots): boolean {
  switch (name) {
    case 'x':
      return rule.x
    case 'path':
      return rule.path
    case 'split':
      return rule.split
    case 'stack':
      return rule.stack
    case 'y':
    case 'series':
      return rule.series !== 0
    default:
      return false
  }
}

// A path is the levels below the axis, outermost first, and it is what a hierarchy is made of.
function readPath(
  value: unknown,
  x: string | undefined,
  where: string,
): { list?: string[] } | { problem: string } {
  if (value === undefined) return {}
  if (!Array.isArray(value) || value.length === 0) {
    return { problem: `${where}\`viz.path\` is a list of the levels below \`viz.x\`` }
  }
  const list: string[] = []
  for (const [at, raw] of value.entries()) {
    const key = readKey(raw)
    if ('problem' in key) return { problem: `${where}\`viz.path[${at}]\` ${key.problem}` }
    if (!key.name) return { problem: `${where}\`viz.path[${at}]\` names a column of the answer` }
    if (key.name === x) return { problem: `${where}\`viz.path[${at}]\` repeats the first level` }
    if (list.includes(key.name)) return { problem: `${where}\`viz.path[${at}]\` is already a level` }
    list.push(key.name)
  }
  return { list }
}

// What is drawn, key by key. A series may not be the axis: the bottom of a picture is a value that
// names a row, and a picture with two of those is a different kind of picture.
function readSeries(
  value: unknown,
  x: string | undefined,
  where: string,
): { list?: ChartSeries[] } | { problem: string } {
  if (value === undefined) return {}
  if (!Array.isArray(value) || value.length === 0) {
    return { problem: `${where}\`viz.series\` is a list of the keys to draw` }
  }

  const list: ChartSeries[] = []
  for (const [at, raw] of value.entries()) {
    const path = `${where}\`viz.series[${at}]\``
    if (!isObject(raw)) {
      return { problem: `${path} is an object: a key, how it is drawn, and which axis` }
    }
    const key = readKey(raw.key)
    if ('problem' in key) return { problem: `${path}.key ${key.problem}` }
    if (!key.name) return { problem: `${path}.key names a column of the answer` }
    if (key.name === x) return { problem: `${path}.key is the axis; a series is a value` }

    // A shape is only chosen per series where there is a shape to choose; a pie's type is optional.
    const type = raw.type ?? 'bar'
    if (type !== 'bar' && type !== 'line') {
      return { problem: `${path}.type is \`bar\` or \`line\`` }
    }
    const axis = raw.axis
    if (axis !== undefined && axis !== 'left' && axis !== 'right') {
      return { problem: `${path}.axis is \`left\` or \`right\`` }
    }
    list.push({ key: key.name, type, axis: axis === 'right' ? 'right' : 'left' })
  }
  return { list }
}

// A drawing names a column of the answer, and there is nothing to check it against until the
// answer exists: what the statement selected is known when it runs, not when the fence is read.
function readKey(value: unknown): { name?: string } | { problem: string } {
  if (value === undefined) return {}
  if (typeof value !== 'string') return { problem: 'is the name of a column in the answer, as a string' }
  const name = value.trim()
  if (!name) return { problem: 'is empty' }
  return { name }
}

// One header per column the statement cannot name well itself. A label for a column the answer does
// not carry is a line nobody sees, which is the same thing every other unused label is.
// How a panel writes its numbers down. Three choices each, so a fence that gets one wrong is told
// which rather than drawing something nobody asked for.
const UNITS = ['none', 'short', 'currency', 'percent', 'bytes', 'duration', 'scientific']

function readFormat(value: unknown, where: string): { format?: PanelFormat } | { problem: string } {
  if (value === undefined || value === null) return {}
  if (typeof value !== 'object' || Array.isArray(value)) {
    return { problem: `${where}: format must be an object` }
  }
  const raw = value as Record<string, unknown>
  const format: PanelFormat = {}
  if (raw.unit !== undefined) {
    const unit = String(raw.unit)
    if (!UNITS.includes(unit)) return { problem: `${where}: unknown unit ${unit}` }
    format.unit = unit as PanelFormat['unit']
  }
  if (raw.decimals !== undefined) {
    const decimals = Number(raw.decimals)
    if (!Number.isInteger(decimals) || decimals < 0 || decimals > 6) {
      return { problem: `${where}: decimals must be a whole number from 0 to 6` }
    }
    format.decimals = decimals
  }
  if (raw.currency !== undefined) format.currency = String(raw.currency).toUpperCase()
  if (raw.bytesMode !== undefined) {
    const mode = String(raw.bytesMode)
    if (mode !== 'binary' && mode !== 'decimal') {
      return { problem: `${where}: bytesMode must be binary or decimal` }
    }
    format.bytesMode = mode
  }
  return { format }
}

function readLabels(value: unknown, where: string): { labels?: Record<string, Localized> } | { problem: string } {
  if (value === undefined) return {}
  if (!isObject(value)) {
    return {
      problem: `${where}\`labels\` maps a column of the answer to the text printed over it`,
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

// The language a label falls back to when the reader's own has none. It has to be a tag rather than
// free text: it is compared against the keys of a language map, and `english` matches nothing.
function readDefaultLocale(value: unknown, where: string): { locale?: string } | { problem: string } {
  if (value === undefined) return {}
  if (typeof value !== 'string' || !TAG.test(value.trim())) {
    return { problem: `${where}\`defaultLocale\` is a language tag — write en, zh or zh-CN` }
  }
  return { locale: value.trim() }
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
