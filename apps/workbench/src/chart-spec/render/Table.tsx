import { useMemo, useState, type CSSProperties, type ReactNode } from 'react'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n'
import type { DatasetAnswer, DatasetShape, PanelCompareAnswer, PanelTone } from '@console/types'
import type { ChartPanel, ChartViz, PanelFormat } from '../model/spec'
import { calendarGrain } from '../model/field'
import { booleanLabels, categoryLabels, figure, formatFor } from '../model/format'
import { tableHeadProps } from '../model/header'
import { lookColumn, ruleFor, type CellLook } from '../model/conditional'
import { changeArrow, changesAt, changeText, compareActive, comparedColumns, comparisonName, pointsScale, type Change } from '../model/compare'
import { columnSums, numericColumns, shareOf, totalsOf } from '../model/totals'

// A table is the one thing here that can be longer than a conversation should be: a page at a time,
// with the range it is showing, so the foot accounts for rows somebody can actually reach.
const TABLE_ROWS = 50

// Sorting is a view of the answer, not a change to it: the rows are already here, and the order they
// arrived in is the one the statement asked for. So the third click puts that order back rather than
// leaving a sort nobody asked for on top of it.
type Sort = { column: number; descending: boolean } | null

export const TOTALS_TEXT: Record<'sum' | 'avg' | 'count', MessageKey> = {
  sum: 'dashboards.totalsSum',
  avg: 'dashboards.totalsAvg',
  count: 'dashboards.totalsCount',
}

/** One column as it is laid out: an answer column, a comparison beside it, or a share of it. */
type Slot =
  | { type: 'value'; column: number }
  | { type: 'change'; column: number; kind: Change['kind'] }
  | { type: 'share'; column: number }

/**
 * A table is the answer's columns under the names a reader should see.
 *
 * The headers come in already resolved: an answer carries keys (`revenue`, `ordered_on`), and
 * turning one into "Revenue" is three lookups deep — the panel's own label, the dataset column's
 * display name, the key itself — which is a decision about the panel rather than about the table.
 */
export function Table({
  answer,
  question,
  shape,
  headers,
  format,
  locale,
  viz,
  compare,
  withRowIndex = true,
}: {
  answer: DatasetAnswer
  question?: ChartPanel['question']
  shape?: DatasetShape
  headers: string[]
  /** How this panel writes its numbers: shortening and unit belong to the panel, not the column. */
  format?: PanelFormat
  locale?: string
  /** What a dashboard panel adds: table style, column formats, rules, totals, comparisons. */
  viz?: ChartViz
  compare?: PanelCompareAnswer | null
  withRowIndex?: boolean
}) {
  const { t, locale: uiLocale } = useI18n()
  const reading = locale ?? uiLocale
  const [page, setPage] = useState(0)
  const [sort, setSort] = useState<Sort>(null)
  const total = answer.rows.length
  const pages = Math.max(1, Math.ceil(total / TABLE_ROWS))
  const current = Math.min(page, pages - 1)
  const start = current * TABLE_ROWS
  const style = viz?.style ?? {}
  const width = answer.columns.length

  const numericAt = useMemo(() => numericColumns(answer.rows, width), [answer.rows, width])
  const labels = useMemo(() => answer.columns.map((key, index) => {
    const expr = question?.select.find((one) => one.key === key)?.expr
    const grain = calendarGrain(expr, shape)
    if (grain) return categoryLabels(answer.rows.map((row) => row[index]), grain)
    return booleanLabels(answer.rows, index, expr, shape, t)
  }), [answer, question, shape, t])
  const looks = useMemo(
    () =>
      answer.columns.map((key, column) =>
        lookColumn(
          answer.rows.map((row) => row[column]),
          ruleFor(viz?.conditional, key),
        ),
      ),
    [answer, viz?.conditional],
  )
  const comparing = compare && compareActive(viz?.compare) ? viz.compare : undefined
  // A scale's two ends, per column, so a cell mixes its own shade between them.
  const scales = useMemo(
    () =>
      answer.columns.map((key) => {
        const rule = ruleFor(viz?.conditional, key)
        return rule?.mode === 'scale' ? scaleVars(rule) : undefined
      }),
    [answer.columns, viz?.conditional],
  )
  const compared = useMemo(
    () => new Set(comparing ? comparedColumns(answer.columns, comparing) : []),
    [answer.columns, comparing],
  )
  // A share of a total is only honest when every row is here.
  const shared = useMemo(
    () =>
      new Set(
        answer.truncated
          ? []
          : answer.columns.flatMap((key, column) =>
              viz?.totals?.shares?.includes(key) && numericAt[column] ? [column] : [],
            ),
      ),
    [answer.columns, answer.truncated, viz?.totals?.shares, numericAt],
  )
  const sums = useMemo(() => columnSums(answer.rows, width), [answer.rows, width])
  const totals = useMemo(
    () =>
      totalsOf(answer.rows, width, viz?.totals, Boolean(answer.truncated), (column) =>
        Boolean(viz?.totals?.columns && !viz.totals.columns.includes(answer.columns[column])),
      ),
    [answer, width, viz?.totals],
  )

  const slots: Slot[] = answer.columns.flatMap((_, column) => [
    { type: 'value' as const, column },
    ...(compared.has(column) && comparing
      ? comparing.kinds.map((kind) => ({ type: 'change' as const, column, kind }))
      : []),
    ...(shared.has(column) ? [{ type: 'share' as const, column }] : []),
  ])

  // Indices are sorted rather than rows, so a row keeps its comparison and its look.
  const order = useMemo(() => {
    const indices = answer.rows.map((_, at) => at)
    if (!sort) return indices
    const columns = collator(reading)
    // Stable: equal values keep the order they arrived in, which is how the answer's own order
    // survives a sort by a column that ties.
    return indices.sort((left, right) => {
      const compared = compareCells(answer.rows[left][sort.column], answer.rows[right][sort.column], columns)
      if (compared !== 0) return sort.descending ? -compared : compared
      return left - right
    })
  }, [answer.rows, sort, reading])

  const visible = order.slice(start, start + TABLE_ROWS)
  // Each sortable header cycles through ascending, descending and the answer's original order.
  const toggle = (column: number) => {
    setSort((was) => {
      if (!was || was.column !== column) return { column, descending: false }
      return was.descending ? null : { column, descending: true }
    })
  }
  const blank = style.empty === 'dash' ? '—' : ''
  // A column may sit where its author put it; the table's own alignment is the fallback, and a
  // number table starts right-aligned because that is how numbers are read.
  const ownAlign = (column: number) => formatFor(answer.columns[column], { viz, format })?.align
  const alignOf = (column: number): 'left' | 'center' | 'right' =>
    ownAlign(column) ?? ((style.align ?? 'auto') === 'auto' && numericAt[column] ? 'right' : 'left')
  const rightAligned = (column: number) => alignOf(column) === 'right'
  const valueText = (value: unknown, column: number) => {
    if (value === null || value === undefined || value === '') return blank
    const label = labels[column]
    if (label) return label(value)
    return figure(value, formatFor(answer.columns[column], { viz, format }), reading)
  }
  // The row the totals are named in: the first column that is not a number.
  const labelColumn = numericAt.findIndex((isNumber) => !isNumber)

  const head = (slot: Slot, at: number) => {
    if (slot.type === 'change') {
      return (
        <th key={`c${at}`} scope="col" data-num="" data-metric={headers[slot.column] ?? answer.columns[slot.column]}>
          {comparisonName(slot.kind, comparing?.offset, t)}
          {comparing?.display === 'baseline' ? ` · ${t('dashboards.compareBaseline')}` : null}
        </th>
      )
    }
    if (slot.type === 'share') {
      return (
        <th key={`s${at}`} scope="col" data-num="" data-metric={headers[slot.column] ?? answer.columns[slot.column]}>
          {t('dashboards.totalsShare')}
        </th>
      )
    }
    const active = sort?.column === slot.column
    return (
      <th
        key={answer.columns[slot.column]}
        scope="col"
        aria-sort={active ? (sort.descending ? 'descending' : 'ascending') : 'none'}
        data-num={rightAligned(slot.column) ? '' : undefined}
        style={{ textAlign: alignOf(slot.column) }}
      >
        <button
          type="button"
          className="wb-chart-sort"
          data-active={active}
          onClick={() => toggle(slot.column)}
        >
          {headers[slot.column] ?? answer.columns[slot.column]}
          <span className="wb-chart-sort-arrow" aria-hidden="true">
            {active ? (sort.descending ? '\u25BC' : '\u25B2') : ''}
          </span>
        </button>
      </th>
    )
  }

  return (
    <div className="wb-chart-stack">
      <div className="wb-chart-scroll">
        <table
          className="wb-chart-table"
          data-density={style.density}
          data-zebra={style.zebra ? '' : undefined}
          data-borders={style.borders}
          data-header={style.header}
          {...tableHeadProps(style.headerFill)}
        >
          <thead>
            <tr>
              {withRowIndex ? <th className="wb-chart-index" scope="col">#</th> : null}
              {slots.map(head)}
            </tr>
          </thead>
          <tbody>
            {visible.map((row, rowAt) => (
              <tr key={row}>
                {withRowIndex ? <th className="wb-chart-index" scope="row">{start + rowAt + 1}</th> : null}
                {slots.map((slot, at) => {
                  if (slot.type === 'change' && compare && comparing) {
                    const fieldFormat = formatFor(answer.columns[slot.column], { viz, format })
                    const scale = pointsScale(fieldFormat)
                    const one = changesAt(compare, comparing, row, slot.column, scale).find(
                      (two) => two.kind === slot.kind,
                    )
                    return (
                      <td key={at} data-num="">
                        <ChangeText one={one} locale={reading} blank="—" format={fieldFormat} />
                      </td>
                    )
                  }
                  if (slot.type === 'share') {
                    const share = shareOf(answer.rows[row][slot.column], sums[slot.column])
                    return (
                      <td key={at} data-num="" className="wb-cell-share">
                        {share === null ? '—' : percentText(share, reading)}
                      </td>
                    )
                  }
                  const value = answer.rows[row][slot.column]
                  return (
                    <Cell
                      key={at}
                      look={looks[slot.column][row]}
                      align={alignOf(slot.column)}
                      text={valueText(value, slot.column)}
                      t={t}
                      scale={scales[slot.column]}
                    />
                  )
                })}
              </tr>
            ))}
          </tbody>
          {totals && viz?.totals ? (
            <tfoot>
              <tr>
                {withRowIndex ? <th className="wb-chart-index" scope="row" /> : null}
                {slots.map((slot, at) => {
                  if (slot.type === 'share') {
                    return (
                      <td key={at} data-num="">
                        {percentText(1, reading)}
                      </td>
                    )
                  }
                  if (slot.type !== 'value') return <td key={at} />
                  if (slot.column === labelColumn) {
                    return (
                      <th key={at} scope="row">
                        {t(TOTALS_TEXT[viz.totals!.fn])}
                      </th>
                    )
                  }
                  const value = totals.values[slot.column]
                  if (value === null) return <td key={at} />
                  const text =
                    viz.totals!.fn === 'count'
                      ? value.toLocaleString(reading)
                      : valueText(value, slot.column)
                  return (
                    <td
                      key={at}
                      data-num={rightAligned(slot.column) ? '' : undefined}
                      style={{ textAlign: alignOf(slot.column) }}
                    >
                      {text}
                    </td>
                  )
                })}
              </tr>
            </tfoot>
          ) : null}
        </table>
      </div>
      {total > TABLE_ROWS ? (
        <div className="wb-chart-pager">
          <span className="wb-chart-range">
            {start + 1}–{Math.min(start + TABLE_ROWS, total)} / {total}
          </span>
          <Button size="sm" variant="ghost" disabled={current === 0} onClick={() => setPage(current - 1)}>
            {t('workbench.previousPage')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={current >= pages - 1}
            onClick={() => setPage(current + 1)}
          >
            {t('workbench.nextPage')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

export function percentText(share: number, locale: string): string {
  return `${(share * 100).toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 })}%`
}

/** A tone as the colour it stands for, on whichever page this is. */
export function toneColor(tone: PanelTone | undefined): string {
  return `rgb(var(--wb-tone-${tone ?? 'accent'}))`
}

/** The two ends of a colour scale, as custom properties the cell's shade is mixed from. */
export function scaleVars(rule?: {
  from?: PanelTone
  to?: PanelTone
  fromColor?: string
  toColor?: string
}): CSSProperties {
  if (!rule) return {}
  return {
    '--wb-scale-low': rule.fromColor ?? toneColor(rule.from ?? 'danger'),
    '--wb-scale-high': rule.toColor ?? toneColor(rule.to ?? 'success'),
  } as CSSProperties
}

/** One cell, dressed by its column's rule: a bar behind it, a shade under it, an icon beside it. */
export function Cell({
  look,
  align,
  text,
  t,
  scale,
}: {
  look?: CellLook
  align?: 'left' | 'center' | 'right'
  text: ReactNode
  t: (key: MessageKey) => string
  /** The scale's two ends, when the column has a colour scale. */
  scale?: CSSProperties
}) {
  const cellStyle: CSSProperties = { ...scale, ...(align ? { textAlign: align } : {}) }
  if (look?.ink) cellStyle.color = look.ink
  if (look?.scale !== undefined) {
    // Mixed toward transparent so the number on top keeps its contrast on either page.
    cellStyle.background = `color-mix(in srgb, color-mix(in srgb, var(--wb-scale-high) ${Math.round(
      look.scale * 100,
    )}%, var(--wb-scale-low)) 26%, transparent)`
  }
  // A leading + is the rule's statement about a positive value; the number already carries one
  // when its format asks for it, and two would be a typo.
  const shown =
    look?.plus && typeof text === 'string' && !text.trim().startsWith('+') ? `+${text}` : text
  return (
    <td
      data-num={align === 'right' ? '' : undefined}
      className={look?.bar !== undefined ? 'wb-cell-barred' : undefined}
      style={cellStyle}
    >
      {look?.bar !== undefined ? (
        <span
          className="wb-cell-bar"
          data-negative={look.negative ? '' : undefined}
          style={{
            width: `${Math.max(2, look.bar * 100)}%`,
            background: `color-mix(in srgb, ${look.color ?? toneColor(look.tone)} 24%, transparent)`,
          }}
          aria-hidden="true"
        />
      ) : null}
      <span className="wb-cell-text">
        {look?.icon ? (
          <ConditionIcon icon={look.icon} color={look.color ?? toneColor(look.tone)} t={t} />
        ) : null}
        {shown}
      </span>
    </td>
  )
}

const ICON_TEXT: Record<NonNullable<CellLook['icon']>, MessageKey> = {
  up: 'dashboards.iconUp',
  down: 'dashboards.iconDown',
  flat: 'dashboards.iconFlat',
  warn: 'dashboards.iconWarn',
  ok: 'dashboards.iconOk',
}

/** The shape is the meaning: a colour alone is not enough for somebody who cannot tell two apart. */
export function ConditionIcon({
  icon,
  color,
  t,
}: {
  icon: NonNullable<CellLook['icon']>
  color: string
  t: (key: MessageKey) => string
}) {
  const shapes: Record<typeof icon, ReactNode> = {
    up: <path d="M6 1.5 10.5 9h-9z" fill="currentColor" stroke="none" />,
    down: <path d="M6 10.5 1.5 3h9z" fill="currentColor" stroke="none" />,
    flat: <path d="M2 6h8" />,
    warn: (
      <>
        <path d="M6 1.5 11 10H1z" />
        <path d="M6 5v2M6 8.6v.1" />
      </>
    ),
    ok: <path d="M2 6.2 4.8 9 10 3" />,
  }
  return (
    <svg
      className="wb-cell-icon"
      width="11"
      height="11"
      viewBox="0 0 12 12"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
      style={{ color }}
      role="img"
      aria-label={t(ICON_TEXT[icon])}
    >
      {shapes[icon]}
    </svg>
  )
}

/** A change written as a reader reads one: an arrow for which way, a percentage for how much. */
export function ChangeText({ one, locale, blank, format }: { one?: Change; locale: string; blank: string; format?: PanelFormat }) {
  const { t } = useI18n()
  const text = one && changeText(one, locale, format)
  if (!one || text === undefined) {
    const reason = t(one?.baseline === 0 ? 'dashboards.compareZero' : 'dashboards.compareNoMatch')
    return (
      <span className="wb-change" data-tone="none" title={reason} aria-label={reason}>
        {blank}
      </span>
    )
  }
  const arrow = changeArrow(one)
  const baseline = one.baseline !== null ? t('dashboards.compareBaseline') + ' · ' + figure(one.baseline, { ...format, zero: undefined }, locale) : undefined
  return (
    <span className="wb-change" data-tone={one.tone} title={baseline}>
      {arrow ? <span className="wb-change-arrow" role="img" aria-label={one.direction === 'up' ? '+' : one.direction === 'down' ? '−' : '='}>{arrow}</span> : null}
      {text}
    </span>
  )
}

// A cell is whatever the answer carried. Numbers sort as numbers even when the engine handed them
// over as text — a column of "9", "10", "100" sorted as text is the one bug every reader notices.
function compareCells(left: unknown, right: unknown, columns: Intl.Collator): number {
  if (left === right) return 0
  // Nothing to the left of a number: an empty cell is not small, it is absent, and it belongs at the
  // end whichever way the column is sorted.
  if (left === null || left === undefined) return 1
  if (right === null || right === undefined) return -1
  if (typeof left === 'number' && typeof right === 'number') return left - right
  const asNumber = Number(left)
  const otherNumber = Number(right)
  if (!Number.isNaN(asNumber) && !Number.isNaN(otherNumber) && left !== '' && right !== '') {
    return asNumber - otherNumber
  }
  return columns.compare(String(left), String(right))
}

// One collator per language, because sorting is the reader's language's business: "ä" sits with "a"
// in one and after "z" in another, and the rows are the same rows either way.
const collators = new Map<string, Intl.Collator>()
function collator(locale: string): Intl.Collator {
  const found = collators.get(locale)
  if (found) return found
  const made = new Intl.Collator(locale, { numeric: true, sensitivity: 'base' })
  collators.set(locale, made)
  return made
}
