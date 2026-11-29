import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Drawer, Field, Input, Modal, Select, Spinner } from '@console/components/ui'
import { PlayIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi as api, ApiError } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { DataSource, DatasetAnswer } from '@console/types'

// The editor is a few megabytes; it arrives with the first workbench anybody opens.
const MonacoSql = lazy(() => import('../editor/MonacoSql'))

/** The rows a person can ask for, and what a statement is given when they say nothing. */
const LIMITS = [100, 500, 1000, 2000]

/**
 * A name turned into the slug a dataset is addressed by. Only a starting point — the field is the
 * reader's to change, and the one thing it may not be is taken.
 */
const slugOf = (name: string) =>
  name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)

/**
 * The SQL workbench: one statement at a time, against one connection.
 *
 * It is for working out what a query should say — the statement goes to the engine as it was written,
 * and the engine's own refusal is the answer when it will not run. Nothing here knows about datasets,
 * columns or measures: those are the semantic layer's, and a person debugging a query is deliberately
 * looking underneath it.
 *
 * Laid out the way a query console is: what you are about to run and the button that runs it above
 * the statement, the statement above its own answer, and the answer filling what is left — so the
 * number being read and the words that produced it are never both off screen.
 *
 * It lives in the console because of what it can do, not who may do it: reaching it takes the
 * platform's "run SQL on data sources" right, and a grant on the connection when the connection is
 * restricted. The workbench offers no such tool.
 */
export function SqlWorkbench({
  source,
  onClose,
}: {
  /** The connection being debugged; null closes the drawer. */
  source: DataSource | null
  onClose: () => void
}) {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()
  const [statement, setStatement] = useState('')
  const [limit, setLimit] = useState(LIMITS[0])
  const [answer, setAnswer] = useState<DatasetAnswer | null>(null)
  const [failure, setFailure] = useState('')
  // Saving the statement as a dataset: the form, its field errors, and whether it is open.
  const [saving, setSaving] = useState(false)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [selectedDomain, setSelectedDomain] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const box = useRef<HTMLTextAreaElement>(null)
  const domains = useQuery({
    queryKey: ['dataset-domains', 'admin'],
    queryFn: api.listDatasetDomains,
    enabled: saving && Boolean(source),
  })
  const availableDomains = domains.data?.items.filter((domain) => domain.dataSourceId === source?.id) ?? []

  // A statement belongs to the connection it was written for: opening another one starts clean rather
  // than running the first connection's text against the second.
  useEffect(() => {
    setStatement('')
    setAnswer(null)
    setFailure('')
    setSaving(false)
    setFields({})
  }, [source?.id])

  useEffect(() => {
    if (source) window.setTimeout(() => box.current?.focus(), 60)
  }, [source])

  const run = useMutation({
    mutationFn: (text: string) =>
      api.debugDataSource(source!.id, { statement: text, maxRows: limit }),
    onSuccess: ({ result }) => {
      setAnswer(result)
      setFailure('')
    },
    onError: (error) => {
      setAnswer(null)
      setFailure(errorText(error))
    },
  })

  const submit = () => {
    const text = statement.trim()
    if (text === '' || run.isPending || !source) return
    run.mutate(text)
  }

  // A statement worth keeping is a dataset: the query is the dataset, and its columns are read back
  // from it rather than typed twice. Nothing is declared here that the dataset editor would declare
  // differently — the flags it gets are the ones `suggest` gives every new dataset.
  const save = useMutation({
    mutationFn: async () => {
      const text = statement.trim()
      const { columns } = await api.suggestDatasetColumns({
        dataSourceId: source!.id,
        kind: 'virtual',
        statement: text,
      })
      return api.createDataset({
        slug: slug.trim(),
        name: name.trim(),
        domainId: selectedDomain,
        dataSourceId: source!.id,
        kind: 'virtual',
        statement: text,
        columns,
        // A new dataset declares no measures: they are a decision made in the dataset editor, and
        // the columns arrive with the flags every dataset starts with.
        measures: [],
      })
    },
    onSuccess: ({ dataset }) => {
      push('success', t('datasources.sqlSaved'), dataset.slug)
      setSaving(false)
      setFields({})
      queryClient.invalidateQueries({ queryKey: ['datasets'] })
      queryClient.invalidateQueries({ queryKey: ['dataset-domains'] })
    },
    onError: (error) => {
      if (error instanceof ApiError) {
        setFields(error.fields)
        if (Object.keys(error.fields).length > 0) return
      }
      setFields({ slug: errorText(error) })
    },
  })

  const openSave = () => {
    const suggested = `${source?.name ?? ''} SQL`.trim()
    setName(suggested)
    setSlug(slugOf(suggested))
    setSelectedDomain('')
    setFields({})
    setSaving(true)
  }

  // Until the editor arrives — and for the keyboard before anybody clicks in it — a plain box takes
  // the same input and runs the same way.
  const fallback = (
    <textarea
      ref={box}
      className="sql-console-fallback mono"
      value={statement}
      placeholder={t('datasources.sqlPlaceholder')}
      spellCheck={false}
      aria-label={t('datasources.sqlStatement')}
      onChange={(event) => setStatement(event.target.value)}
      onKeyDown={(event) => {
        if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
          event.preventDefault()
          submit()
        }
      }}
    />
  )

  return (
    <Drawer
      open={Boolean(source)}
      onClose={onClose}
      wide
      title={t('datasources.sqlTitle')}
      description={source?.name}
    >
      <div className="sql-console">
        <div className="sql-console-bar">
          <Button
            variant="primary"
            size="sm"
            icon={<PlayIcon size={13} />}
            loading={run.isPending}
            disabled={statement.trim() === ''}
            onClick={submit}
          >
            {t('datasources.sqlRun')}
          </Button>
          <Button
            variant="secondary"
            size="sm"
            disabled={statement.trim() === '' || !can('data:datasets:create')}
            onClick={openSave}
          >
            {t('datasources.sqlSaveDataset')}
          </Button>
          <span className="sql-console-hint">{t('datasources.sqlRunHint')}</span>
          <label className="sql-console-limit">
            <span>{t('datasources.sqlLimit')}</span>
            <select
              value={limit}
              aria-label={t('datasources.sqlLimit')}
              onChange={(event) => setLimit(Number(event.target.value))}
            >
              {LIMITS.map((one) => (
                <option key={one} value={one}>
                  {one}
                </option>
              ))}
            </select>
          </label>
        </div>

        <div className="sql-console-editor">
          <Suspense fallback={fallback}>
            <MonacoSql value={statement} onChange={setStatement} onRun={submit} />
          </Suspense>
        </div>

        <div className="sql-console-results">
          <div className="sql-console-results-head">
            <span className="sql-console-results-title">{t('datasources.sqlResults')}</span>
            {answer ? (
              <span className="sql-console-meta">
                {t('datasources.sqlRows', {
                  count: String(answer.rowCount),
                  ms: String(answer.elapsedMs),
                })}
                {answer.truncated ? ` · ${t('datasources.sqlTruncated')}` : ''}
              </span>
            ) : null}
          </div>

          {failure ? (
            <p className="sql-console-failure" role="alert">
              {failure}
            </p>
          ) : run.isPending ? (
            <div className="sql-console-empty">
              <Spinner />
            </div>
          ) : !answer ? (
            <p className="sql-console-empty">{t('datasources.sqlAwaiting')}</p>
          ) : answer.columns.length === 0 ? (
            <p className="sql-console-empty">{t('datasources.sqlNoColumns')}</p>
          ) : (
            <div className="sql-grid-scroll">
              <table className="sql-grid">
                <thead>
                  <tr>
                    <th className="sql-grid-index" scope="col">
                      #
                    </th>
                    {answer.columns.map((column) => (
                      <th key={column} scope="col">
                        {column}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {answer.rows.map((row, index) => (
                    <tr key={index}>
                      <th className="sql-grid-index" scope="row">
                        {index + 1}
                      </th>
                      {row.map((value, cell) => (
                        <td key={cell}>
                          {value === null || value === undefined ? (
                            <span className="sql-grid-null">∅</span>
                          ) : (
                            String(value)
                          )}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </div>

      <Modal
        open={saving}
        onClose={() => setSaving(false)}
        title={t('datasources.sqlSaveTitle')}
        description={t('datasources.sqlSaveHint')}
        size="sm"
        footer={
          <>
            <Button variant="ghost" onClick={() => setSaving(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              loading={save.isPending}
              disabled={name.trim() === '' || slug.trim() === '' || !domains.isSuccess ||
                (selectedDomain !== '' && !availableDomains.some((domain) => domain.id === selectedDomain))}
              onClick={() => {
                setFields({})
                save.mutate()
              }}
            >
              {t('datasources.sqlSaveSubmit')}
            </Button>
          </>
        }
      >
        <div className="dialog-stack">
          <Field label={t('datasets.name')} error={fields.name}>
            <Input
              value={name}
              autoFocus
              onChange={(event) => {
                setName(event.target.value)
                if (slug === '' || slug === slugOf(name)) setSlug(slugOf(event.target.value))
              }}
            />
          </Field>
          <Field label={t('datasets.slug')} error={fields.slug}>
            <Input value={slug} onChange={(event) => setSlug(event.target.value)} />
          </Field>
          {domains.isPending ? <Spinner /> : domains.isError ? (
            <p className="field-error" role="alert">{errorText(domains.error)}</p>
          ) : (
            <Field label={t('datasets.domain')} htmlFor="sql-dataset-domain" error={fields.domainId}
              hint={selectedDomain === '' ? t('datasets.standaloneHint') : undefined}>
              <Select id="sql-dataset-domain" value={selectedDomain} onChange={(event) => setSelectedDomain(event.target.value)}>
                <option value="">{t('datasets.standalone')}</option>
                {availableDomains.map((domain) => <option key={domain.id} value={domain.id}>{domain.name}</option>)}
              </Select>
            </Field>
          )}
          {fields.statement ? (
            <p className="sql-console-failure" role="alert">
              {fields.statement}
            </p>
          ) : null}
        </div>
      </Modal>
    </Drawer>
  )
}
