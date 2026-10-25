import { lazy, Suspense, useMemo, useState, type CSSProperties } from 'react'
import { useQuery } from '@tanstack/react-query'
import { RefreshIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, api } from '@console/lib/api'
import type { DatasetAnswer, DatasetShape } from '@console/types'
import { label } from './format'
import { Number as NumberView } from './Number'
import { Table } from './Table'
import type { ChartKind, ChartPanel } from './spec'
import { pickText, sourceOf } from './text'

// The charting library arrives with the first chart and not before. A conversation is mostly
// text, and a table and a single number are drawn by this app rather than by a library.
const Chart = lazy(() => import('./Chart'))

// One panel, as a card: a fence of its own, an answer of its own, a header of its own. A row is
// several of these side by side, which is why the card knows nothing about rows.
export default function ChartCard({ panel }: { panel: ChartPanel }) {
  const { t, locale } = useI18n()
  // The statement is folded away by default: a picture is read at a glance, and the SQL is what
  // somebody opens when the picture and the numbers disagree.
  const [sqlOpen, setSqlOpen] = useState(false)
  // The panel's own title, in the reader's language: a fence written once reads the same everywhere,
  // one written per language says what this reader calls it.
  const title = pickText(panel.title, locale)
  // The question is an object, so the key is its text: two panels that ask the same thing share
  // one answer, and a re-render does not look like a new question.
  const asked = useMemo(() => JSON.stringify(panel.question), [panel.question])
  const answer = useQuery({
    queryKey: ['chart', panel.dataset, asked],
    queryFn: () => api.askDataset(panel.dataset, panel.question, panel.range),
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
  })
  // What the columns are called. A second request because it is a second question — the answer
  // carries keys, and the display name of a column is the dataset's business rather than the
  // answer's — and it is asked once per dataset rather than once per panel.
  const shape = useQuery({
    queryKey: ['dataset-shape', panel.dataset],
    queryFn: () => api.datasetShape(panel.dataset),
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
  })

  return (
    <figure
      className="wb-chart"
      // Only a panel in a row has a share; one on its own line takes the line.
      style={panel.span ? ({ '--wb-span': panel.span } as CSSProperties) : undefined}
      data-kind={panel.viz.kind}
      // The controls stay hidden until the block is looked at, except when there is something to
      // say about them: a refresh in flight (the first load says so in the body instead), or an
      // answer that failed and can be asked for again.
      data-tools={(!answer.isPending && answer.isFetching) || answer.isError ? '' : undefined}
    >
      <div className="wb-chart-tools">
        {/* A panel is named here; a reply is named by the sentence above it, so this is empty
            there and the strip is just the room the controls need. */}
        {title ? <span className="wb-chart-title">{title}</span> : null}
        <div className="wb-chart-aside">
          {/* What the answer cost, where a reader has to go looking for it: a row count and a
              duration are how you tell a cached answer from a fresh one, not something to read
              every time the picture is looked at. */}
          {answer.data ? (
            <span className="wb-chart-meta">
              {t('workbench.chartRowCount', { count: answer.data.rowCount })}
              {` · ${answer.data.elapsedMs} ms`}
            </span>
          ) : null}
          {answer.data?.sql ? (
            <button
              type="button"
              className="wb-chart-sql-toggle"
              aria-expanded={sqlOpen}
              onClick={() => setSqlOpen(!sqlOpen)}
              title={t('workbench.chartSqlTitle')}
            >
              {t('workbench.chartSql')}
            </button>
          ) : null}
          <button
            type="button"
            className="wb-chart-refresh"
            onClick={() => void answer.refetch()}
            disabled={answer.isFetching}
            aria-label={t('workbench.chartRefresh')}
            title={t('workbench.chartRefresh')}
          >
            {answer.isFetching ? t('workbench.chartReading') : <RefreshIcon size={12} />}
          </button>
        </div>
      </div>

      {sqlOpen && answer.data?.sql ? (
        <pre className="wb-chart-sql" aria-label={t('workbench.chartSqlTitle')}>
          {answer.data.source ? `-- ${answer.data.source}\n` : ''}
          {answer.data.sql}
        </pre>
      ) : null}
      {answer.isPending ? <p className="wb-chart-note">{t('workbench.chartReading')}</p> : null}
      {answer.isError ? (
        <p className="wb-chart-note wb-chart-bad">{reason(answer.error)}</p>
      ) : null}
      {answer.data ? (
        <Body panel={panel} answer={answer.data} shape={shape.data?.dataset} locale={locale} />
      ) : null}
      {/* Said only when it is true: a drawing that is not the whole answer has to say so, or it
          is read as the whole answer. */}
      {answer.data?.truncated ? (
        <p className="wb-chart-note">
          {t('workbench.chartTruncated', { shown: answer.data.rows.length })}
        </p>
      ) : null}
    </figure>
  )
}

// A refused question comes back as the answer to a form: a sentence meant for a form, with the
// reasons in `fields`. There is no form here, so the reasons are what gets said.
function reason(error: unknown): string {
  if (error instanceof ApiError) {
    const reasons = Object.values(error.fields)
    if (reasons.length > 0) return reasons.join('; ')
  }
  return error instanceof Error ? error.message : String(error)
}

// What the answer becomes: the kind the spec asked for, or the refusal that says why it cannot be
// drawn. Both are the panel's answer, so both are decided here.
function Body({
  panel,
  answer,
  shape,
  locale,
}: {
  panel: ChartPanel
  answer: DatasetAnswer
  shape?: DatasetShape
  locale: string
}) {
  const { t } = useI18n()
  const { kind, x, y } = panel.viz

  // Reading the two columns is the only work here worth keeping, and the answer does not change
  // while a reply is still arriving — so a token of the sentence after the fence does not redraw
  // the chart.
  const drawn = useMemo(() => read(answer, kind, x, y), [answer, kind, x, y])
  const headers = useMemo(
    () => headersOf(answer.columns, panel, shape, locale),
    [answer.columns, panel, shape, locale],
  )

  if (answer.rows.length === 0) {
    return <p className="wb-chart-note">{t('workbench.chartEmpty')}</p>
  }

  if (kind === 'number') {
    // Anything that is not one cell is a table wearing a number's name, and a table is what it
    // gets rather than a figure that hides the rest of the answer.
    if (answer.columns.length === 1 && answer.rows.length === 1) {
      return <NumberView value={answer.rows[0][0]} caption={headers[0]} />
    }
    return <Table answer={answer} headers={headers} />
  }

  if (kind === 'line' || kind === 'bar') {
    if (drawn.missing !== undefined) {
      return (
        <p className="wb-chart-note wb-chart-bad">
          {t('workbench.chartMissingColumn', { column: drawn.missing })}
        </p>
      )
    }
    if (drawn.values.length === 0) {
      return (
        <p className="wb-chart-note wb-chart-bad">
          {t('workbench.chartNotNumeric', { column: y ?? '' })}
        </p>
      )
    }
    // The box is held open while the library loads, so the sentence under the fence does not
    // jump once the picture arrives.
    return (
      <Suspense fallback={<div className="wb-chart-canvas" />}>
        <Chart kind={kind} labels={drawn.labels} values={drawn.values} />
      </Suspense>
    )
  }

  return <Table answer={answer} headers={headers} />
}

/**
 * What to print over each column of the answer.
 *
 * Three places, in order of how close each one is to this drawing: the panel's own labels, then the
 * display name the dataset gives the column the key came from, then the key. The last is not a
 * failure — `revenue` is a perfectly readable header — it is what the answer is carried under, and
 * it is the only thing left when neither the panel nor the dataset has said anything.
 *
 * The dataset is consulted across its measures as well as its columns: `select: {column: revenue}`
 * names a measure as often as a column, and both carry display names.
 */
function headersOf(
  columns: string[],
  panel: ChartPanel,
  shape: DatasetShape | undefined,
  locale: string,
): string[] {
  const named = new Map<string, string>()
  for (const one of [...(shape?.columns ?? []), ...(shape?.measures ?? [])]) {
    if (!one.labels) continue
    const text = pickText(one.labels, locale, shape?.defaultLocale)
    if (text) named.set(one.name, text)
  }

  return columns.map((key) => {
    const own = pickText(panel.labels?.[key], locale)
    if (own) return own
    const source = sourceOf(panel.question, key)
    return (source && named.get(source)) ?? key
  })
}

interface Drawn {
  /** The column the answer does not have, when the spec named one it does not have. */
  missing?: string
  labels: string[]
  values: number[]
}

// A spec names its columns, and an answer that has none of those names is an answer to a
// different question — which is a refusal, not an empty drawing.
function read(answer: DatasetAnswer, kind: ChartKind, x?: string, y?: string): Drawn {
  const drawn: Drawn = { labels: [], values: [] }
  if (kind !== 'line' && kind !== 'bar') return drawn

  const missing = [x, y].find((name) => !name || !answer.columns.includes(name))
  if (missing !== undefined) return { ...drawn, missing: missing ?? '' }

  const xi = answer.columns.indexOf(x ?? '')
  const yi = answer.columns.indexOf(y ?? '')
  for (const row of answer.rows) {
    const value = Number(row[yi])
    // A row whose value is not a number cannot be drawn, and it is dropped rather than plotted as
    // zero — zero would be a statement the answer never made.
    if (!Number.isFinite(value)) continue
    drawn.labels.push(label(row[xi]))
    drawn.values.push(value)
  }
  return drawn
}
