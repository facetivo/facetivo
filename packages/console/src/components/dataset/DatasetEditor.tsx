import { PlusIcon } from '@console/components/icons'
import { Button, Combobox, Field, IconButton, Input, Modal, Select, Tabs, Toggle } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { DatasetImportSection, mergeColumns } from './DatasetPort'
import { DatasetRelations } from './DatasetRelations'
import { expressionProblem, nameProblem, slugProblem, timeProblem } from '../../lib/validation'
import type { DatasetFile, MergeMode } from './DatasetPort'
import { catalogs, isLocale, locales, type Locale } from '@console/i18n/locales'
import { ApiError, api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type {
  DataSource,
  Dataset,
  DatasetColumn,
  DatasetKind,
  DatasetMeasure,
  DatasetPreview,
  DatasourceGrant,
} from '@console/types'
import Editor from '@monaco-editor/react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { ColumnTable } from './ColumnTable'
import { TableGrid } from './TableGrid'
import { MeasureTable } from './MeasureTable'

type Tab = 'source' | 'columns' | 'measures' | 'access' | 'relations'

// A field that is wrong on another tab is a field nobody sees, so these decide where to look.
const SOURCE_FIELDS = [
  'slug',
  'name',
  'dataSourceId',
  'kind',
  'table',
  'schema',
  'statement',
  'defaultLocale',
]

// Monaco is a megabyte of editor. The dialog pulls it in when it is opened on a query, so the
// console's first load does not carry it; `loader.config` runs inside that module, which is why
// the editor is only rendered after this resolves.
let editorReady: Promise<unknown> | null = null
const loadEditor = () => (editorReady ??= import('../../lib/monaco'))

/**
 * One dataset: where it comes from, what its columns mean, what its measures are, who may ask.
 *
 * The columns are a table because that is what they are — one row per column, one column per fact,
 * read down a column at a glance. What does not fit in a row (the query, which can be pages long)
 * opens in a drawer instead of stretching the form around it.
 */
// A time column says how it is stored: that is what every filter on it is written in. The dropdown
// shows "layout" for a column that has not said yet, so it is written down when the column enters the
// form — a chooser that displays a value it has not stored is showing something untrue.
function withTimeKind<T extends DatasetColumn & { derived?: boolean }>(column: T): T {
  const node = {
    ...column,
    ...(column.fields !== undefined ? { fields: column.fields.map(withTimeKind) } : {}),
    ...(column.element ? { element: withTimeKind(column.element) } : {}),
    ...(column.key ? { key: withTimeKind(column.key) } : {}),
    ...(column.value ? { value: withTimeKind(column.value) } : {}),
  }
  if (!node.temporal || node.format?.kind) return node
  // Native temporal types carry their encoding; only text and numeric times need a format.
  if (['date', 'time', 'datetime', 'instant'].includes(node.dataType)) return node
  return { ...node, format: { ...node.format, kind: 'layout' } }
}

function columnForSave({ derived, ...column }: DatasetColumn & { derived?: boolean }): DatasetColumn {
  return {
    ...column,
    ...(column.fields !== undefined ? { fields: column.fields.map(columnForSave) } : {}),
    ...(column.element ? { element: columnForSave(column.element) } : {}),
    ...(column.key ? { key: columnForSave(column.key) } : {}),
    ...(column.value ? { value: columnForSave(column.value) } : {}),
  }
}

export function DatasetEditor({
  open,
  dataset,
  sources,
  onClose,
  onSaved,
  onDelete,
  canWrite: canWriteProp,
  canDelete: canDeleteProp,
  home: homeProp,
}: {
  open: boolean
  dataset: Dataset | null
  sources: DataSource[]
  onClose: () => void
  onSaved: () => void
  onDelete: (dataset: Dataset) => void
  /** Page-level write access still requires the create or update capability. */
  canWrite?: boolean
  /** Delete access is independent; workbench pages may pass the existing own/delete decision. */
  canDelete?: boolean
  /** Where this form is describing a dataset: `admin` in the console's catalogue, `workbench` in
   *  somebody's own. Left out, the workbench — a page that does not say is not the console. */
  /** The space a new dataset is filed in, when the page already knows it: a form opened inside one
   *  space does not ask which one, it says so. Left out, the form offers the choice. */
  home?: string
}) {
  const { t, errorText, fieldText, locale } = useI18n()
  const { can } = useAuth()
  // Source reads require source management; saving declared metadata requires dataset access.
  const canReadSource = can('data:datasources:update')
  const canWrite =
    (canWriteProp ?? true) && can(dataset ? 'data:datasets:update' : 'data:datasets:create')
  const canDelete = canDeleteProp ?? can('data:datasets:delete')
  // The page already decided the theme; reading it from the document avoids a second provider.
  const dark = document.documentElement.dataset.theme === 'dark'
  const { push } = useToast()
  const queryClient = useQueryClient()
  // The groups this person may file into: their own membership, which is the same list the server
  // would check a write against.
  const groupsQuery = useQuery({
    queryKey: ['groups', 'mine'],
    queryFn: () => api.listGroups({ mine: '1', pageSize: 100 }),
    staleTime: 60_000,
  })
  const groups = groupsQuery.data?.items ?? []

  const [tab, setTab] = useState<Tab>('source')
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [dataSourceId, setDataSourceId] = useState('')
  const [kind, setKind] = useState<DatasetKind>('physical')
  // Rows of a table dataset, edited in the grid and sent as the content of the definition.
  const [rows, setRows] = useState<unknown[][]>([])
  const [schema, setSchema] = useState('')
  const [table, setTable] = useState('')
  const [statement, setStatement] = useState('')
  const [description, setDescription] = useState('')
  // The language the columns' display names are written in. It is what a reader whose own language
  // has no name for a column falls back to, so it is a language and not a switch.
  const [defaultLocale, setDefaultLocale] = useState<Locale>(locale)
  // Which language the name and the description of the open row are being written in. One value
  // for the whole editor, the way an agent's editor has one for the whole page: switching tabs or
  // rows is not a reason to change the language you are writing.
  const [contentLocale, setContentLocale] = useState<Locale>(locale)
  const [enabled, setEnabled] = useState(true)
  const [restricted, setRestricted] = useState(false)
  // A dimension table is joined by tables that do not exist yet, so it says "anybody may read me"
  // instead of naming each of them.
  const [openToJoin, setOpenToJoin] = useState(false)
  // Kept as the text somebody typed rather than as a number, because an empty box and a zero are
  // different answers here: empty is "whatever the platform says", and zero would be a wall clock
  // that refuses every statement.
  const [queryTimeout, setQueryTimeout] = useState('')
  const [answerTtl, setAnswerTtl] = useState('')
  const [refresh, setRefresh] = useState('')
  // Which group the dataset is filed in. Empty is a legitimate answer: its maker's own, offered
  // everywhere they work, which is what a dataset described before groups existed already is.
  const [group, setGroup] = useState('')
  // A column is either a fact about the source or a value this dataset computes. Only the second
  // has a name and an expression of its own; the first has the name the table gave it, and letting
  // somebody retype that is how a dataset stops matching its table.
  const [columns, setColumns] = useState<(DatasetColumn & { derived?: boolean })[]>([])
  const [measures, setMeasures] = useState<DatasetMeasure[]>([])
  const [grants, setGrants] = useState<DatasourceGrant[]>([])
  const [grantsTouched, setGrantsTouched] = useState(false)

  // The catalogue comes from the connection rather than from memory: a schema nobody can spell is a
  // schema that gets typed wrong. A failed read leaves both fields as text instead of emptying them.
  const origin = sources.find((source) => source.id === dataSourceId)
  // Two questions in the order the form asks them: which schemas this connection has, then the
  // tables inside the one that was picked. Asking for both at once means reading every table of
  // every database to draw one dropdown.
  const schemaQuery = useQuery({
    queryKey: ['datasource-schemas', origin?.slug ?? ''],
    queryFn: () => api.dataSourceSchemas(origin!.slug),
    enabled: open && canReadSource && Boolean(origin?.slug),
    staleTime: 60_000,
    retry: false,
  })
  const schemas = useMemo(
    () => canReadSource ? (schemaQuery.data?.items ?? []).map((entry) => entry.name).filter(Boolean).sort() : [],
    [canReadSource, schemaQuery.data],
  )
  const tableQuery = useQuery({
    queryKey: ['datasource-tables', origin?.slug ?? '', schema],
    queryFn: () => api.dataSourceTables(origin!.slug, schema || undefined),
    // No schema picked is the connection's own database, which the server knows: asking for the
    // tables of it is not the same question as asking for nothing.
    enabled: open && canReadSource && Boolean(origin?.slug),
    staleTime: 60_000,
    retry: false,
  })
  const tablesInSchema = useMemo(
    () => canReadSource ? tableQuery.data?.items ?? [] : [],
    [canReadSource, tableQuery.data],
  )

  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [reading, setReading] = useState(false)
  const [editorLoaded, setEditorLoaded] = useState(false)
  const [expanded, setExpanded] = useState<number | null>(null)
  const [measureExpanded, setMeasureExpanded] = useState<number | null>(null)
  const [preview, setPreview] = useState<DatasetPreview | null>(null)
  const [previewOpen, setPreviewOpen] = useState(false)
  const [previewing, setPreviewing] = useState(false)

  // A file fills this row: its columns and measures replace or merge with what is on screen, and
  // nothing is written until Save. Columns it does not mention stay, because a file about two
  // columns is not a statement that the other ten are gone.
  const applyFile = (file: DatasetFile, mode: MergeMode) => {
    const merged = mergeColumns(columns, file.dataset.columns, mode)
    setColumns(merged.columns.map((column) => withTimeKind({
      ...column, derived: Boolean(column.expression),
    })))
    // A file without measures says nothing about them; clearing this row's would be an inference
    // the file did not make, and the one thing nobody expects an import to do.
    if (file.dataset.measures.length > 0) setMeasures(file.dataset.measures)
    // The rows are what a table dataset is; a file that carries none leaves what this one holds.
    if ((file.dataset.kind === 'table' || kind === 'table') && file.dataset.rows) {
      setRows(file.dataset.rows)
    }
    if (!description.trim()) setDescription(file.dataset.description)
    if (!dataset) {
      // Creating: the file also decides what kind of dataset this is, and its query.
      setKind(file.dataset.kind)
      setStatement(file.dataset.statement)
      if (!name.trim()) setName(file.dataset.name)
    }
    const parts = [
      t('datasets.importApplied', {
        added: merged.added,
        updated: merged.updated,
        measures: file.dataset.measures.length,
      }),
    ]
    if (merged.kept) parts.push(t('datasets.importKept', { kept: merged.kept }))
    if (merged.incompatible) parts.push(t('datasets.schemaPermissionsReset'))
    push('success', t('datasets.import'), parts.join(' '))
  }


  // The list carries counts, not children: a row knows it has three columns and not what they
  // mean. One read fills the form, cached for the life of the dialog — a refetch would rewrite
  // the columns somebody is in the middle of editing.
  const detailQuery = useQuery({
    queryKey: ['dataset', dataset?.id],
    queryFn: () => api.dataset(dataset!.id),
    enabled: open && Boolean(dataset),
    staleTime: Number.POSITIVE_INFINITY,
  })

  const userQuery = useQuery({
    queryKey: ['users', 'grant-picker'],
    queryFn: () => api.listUsers({ page: 1, pageSize: 100 }),
    enabled: tab === 'access',
  })
  const groupQuery = useQuery({
    queryKey: ['groups', 'grant-picker'],
    queryFn: () => api.listGroups({ page: 1, pageSize: 100 }),
    enabled: tab === 'access',
  })

  const grantQuery = useQuery({
    queryKey: ['dataset-grants', dataset?.id],
    queryFn: () => api.datasetGrants(dataset!.id),
    enabled: Boolean(dataset) && restricted,
  })

  useEffect(() => {
    if (!open) return
    const full = detailQuery.data?.dataset ?? dataset
    setName(full?.name ?? '')
    setSlug(full?.slug ?? '')
    setDataSourceId(full?.dataSourceId ?? sources[0]?.id ?? '')
    setKind(full?.kind ?? 'physical')
    setRows(full?.rows ?? [])
    setSchema(full?.schema ?? '')
    setTable(full?.table ?? '')
    setStatement(full?.statement ?? '')
    setDescription(full?.description ?? '')
    // A dataset nobody has written display names for yet is written in the language this person is
    // reading the console in, which is the language they will type a name in.
    setDefaultLocale(isLocale(full?.defaultLocale) ? full.defaultLocale : locale)
    // The rows open in the language the content is declared to be in, not the one this person
    // happens to read: opening an English dataset in Chinese would show an empty name box while the
    // real header sat one tab away.
    setContentLocale(isLocale(full?.defaultLocale) ? full.defaultLocale : locale)
    setEnabled(full?.enabled ?? true)
    setRestricted(full?.restricted ?? false)
    setOpenToJoin(full?.openToJoin ?? false)
    setQueryTimeout(full?.queryTimeoutSeconds ? String(full.queryTimeoutSeconds) : '')
    setAnswerTtl(full?.answerTtlSeconds ? String(full.answerTtlSeconds) : '')
    setRefresh(full?.refreshSeconds ? String(full.refreshSeconds) : '')
    setGroup(full?.groupId ?? homeProp ?? '')
    setColumns((full?.columns ?? []).map((column) => withTimeKind({
      ...column,
      derived: Boolean(column.expression),
    })))
    setMeasures(full?.measures ?? [])
    setGrants([])
    setGrantsTouched(false)
    setTab('source')
    setExpanded(null)
    setMeasureExpanded(null)
    setFields({})
    setError('')
    setSaving(false)
    // The connection list is read inside, not depended on: a refetch would otherwise reset the
    // form somebody is halfway through filling in.
  }, [open, dataset?.id, detailQuery.data])

  useEffect(() => {
    if (!open || kind !== 'virtual' || editorLoaded) return
    void loadEditor().then(() => setEditorLoaded(true))
  }, [open, kind, editorLoaded])

  useEffect(() => {
    if (!grantQuery.data) return
    setGrants(grantQuery.data.grants)
  }, [grantQuery.data])

  const principals = useMemo(() => {
    const users = (userQuery.data?.items ?? []).map((user) => ({
      key: `user:${user.id}`,
      label: user.name,
    }))
    const groups = (groupQuery.data?.items ?? []).map((group) => ({
      key: `group:${group.id}`,
      label: group.name,
    }))
    return [...users, ...groups]
  }, [userQuery.data, groupQuery.data])

  const columnCount = columns.length

  // Whatever makes a column a time — ticking it, reading it from the source — also decides how it is
  // stored, so the default encoding is recorded at that moment rather than left for the save to guess.
  const updateColumn = (index: number, patch: Partial<DatasetColumn>) => {
    setColumns((current) =>
      current.map((column, at) => (at === index ? withTimeKind({ ...column, ...patch }) : column)),
    )
  }

  // The same rules the server checks, asked here so the button says "not yet" instead of the dialog
  // saying "no" after a round trip. The server still decides; this only stops an obvious mistake.
  const blocking = (() => {
    if (slugProblem(slug)) return true
    const names = new Map<string, number>()
    for (const column of columns) {
      const key = column.name.trim().toLowerCase()
      if (key) names.set(key, (names.get(key) ?? 0) + 1)
    }
    for (const column of columns) {
      const key = column.name.trim().toLowerCase()
      if (column.derived && nameProblem(column.name, (names.get(key) ?? 0) > 1)) return true
      if (timeProblem(column, true)) return true
    }
    const measureNames = new Map<string, number>()
    for (const measure of measures) {
      const key = measure.name.trim().toLowerCase()
      if (key) measureNames.set(key, (measureNames.get(key) ?? 0) + 1)
    }
    for (const measure of measures) {
      const key = measure.name.trim().toLowerCase()
      if (nameProblem(measure.name, (measureNames.get(key) ?? 0) > 1)) return true
      if (expressionProblem(measure.expression)) return true
    }
    return false
  })()

  const updateMeasure = (index: number, patch: Partial<DatasetMeasure>) => {
    setMeasures((current) =>
      current.map((measure, at) => (at === index ? { ...measure, ...patch } : measure)),
    )
  }

  const runPreview = async () => {
    if (!canReadSource) return
    press('dataset.preview')
    setPreviewing(true)
    setError('')
    try {
      const result = await api.previewDataset({
        dataSourceId,
        kind,
        schema: kind === 'physical' ? schema : undefined,
        table: kind === 'physical' ? table : undefined,
        statement: kind === 'virtual' ? statement : undefined,
      })
      setPreview(result)
      setPreviewOpen(true)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setPreviewing(false)
    }
  }

  const readColumns = async () => {
    if (!canReadSource) return
    setReading(true)
    setError('')
    try {
      const result = await api.suggestDatasetColumns({
        dataSourceId,
        kind,
        schema: kind === 'physical' ? schema : undefined,
        table: kind === 'physical' ? table : undefined,
        statement: kind === 'virtual' ? statement : undefined,
      })
      // Reading the source says what the table has; it does not say what the dataset means, and it
      // is not a rewrite: every column keeps its place, a calculated column is untouched (the
      // source cannot describe it), a column the source no longer returns stays where it was, and
      // only genuinely new columns are appended. The bin is the only thing that removes one.
      setColumns((current) => mergeColumns(current, result.columns, 'merge', 'discovery').columns
        .map((column) => withTimeKind({ ...column, derived: column.derived ?? Boolean(column.expression) })))
      push('info', t('datasets.readColumns'), t('datasets.readSchemaHint'))
    } catch (err) {
      setError(errorText(err))
    } finally {
      setReading(false)
    }
  }

  // The chip is the picker: adding one puts an empty chip in the list with the choice inside it,
  // instead of asking for a choice in one place and showing its result in another.
  const addGrant = () => {
    setGrants((current) => [...current, { principalType: 'user', principalId: '', name: '' }])
  }

  const pickGrant = (index: number, key: string) => {
    if (!key) return
    const [type, id] = key.split(':')
    const name = principals.find((item) => item.key === key)?.label ?? id
    setGrants((current) => {
      const taken = current.some(
        (grant, at) => at !== index && grant.principalId === id && grant.principalType === type,
      )
      if (taken) return current.filter((_, at) => at !== index)
      return current.map((grant, at) =>
        at === index ? { principalType: type as 'user' | 'group', principalId: id, name } : grant,
      )
    })
    setGrantsTouched(true)
  }

  const save = async () => {
    if (!canWrite) return
    setSaving(true)
    setFields({})
    setError('')
    const payload = {
      slug,
      name,
      dataSourceId,
      kind,
      schema: kind === 'physical' ? schema : '',
      table: kind === 'physical' ? table : '',
      statement: kind === 'virtual' ? statement : '',
      // Rows travel with the definition: a table dataset is its columns and its content, and a save
      // that left the rows out would mean "empty it".
      rows: kind === 'table' ? rows : undefined,
      description,
      defaultLocale,
      enabled,
      restricted,
      openToJoin,
      // Zero is what "no override" travels as: the server turns it into nothing, so clearing the
      // box is how somebody takes a bound off a dataset.
      // A local table issues no query, so it carries none of the costs of one: the fields are hidden
      // for it, and a dataset that used to be a table does not keep a bound it can no longer show.
      queryTimeoutSeconds: kind === 'table' || queryTimeout.trim() === '' ? 0 : Number(queryTimeout),
      answerTtlSeconds: kind === 'table' || answerTtl.trim() === '' ? 0 : Number(answerTtl),
      refreshSeconds: kind === 'table' || refresh.trim() === '' ? 0 : Number(refresh),
      groupId: group === '' ? null : group,
      columns: columns.map(columnForSave),
      measures,
    }
    try {
      press(dataset ? 'dataset.update' : 'dataset.create')
      const saved = dataset
        ? await api.updateDataset(dataset.id, { ...payload, expectedVersion: dataset.version })
        : await api.createDataset(payload)
      if (restricted && grantsTouched) {
        await api.setDatasetGrants(
          saved.dataset.id,
          grants.filter((grant) => grant.principalId),
        )
      }
      // The detail read is cached for the life of the dialog, so a save has to replace it by hand:
      // without this, reopening shows the columns from before the edit — a removed column comes
      // back, and the only way to see it gone would be to reload the page.
      queryClient.setQueryData(['dataset', saved.dataset.id], saved)
      push('success', dataset ? t('datasets.saved') : t('datasets.created'), saved.dataset.name)
      onSaved()
    } catch (err) {
      if (err instanceof ApiError && Object.keys(err.fields).length > 0) {
        setFields(fieldText(err))
        const wrong = Object.keys(err.fields)
        if (wrong.some((key) => SOURCE_FIELDS.includes(key))) setTab('source')
        if (wrong.includes('columns')) setTab('columns')
        if (wrong.includes('measures')) setTab('measures')
        if (wrong.includes('grants')) setTab('access')
      } else {
        setError(errorText(err))
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <Modal
        open={open}
        onClose={onClose}
        size="xl"
        title={dataset ? name || dataset.name : t('datasets.new')}
        description={
          dataset
            ? `${dataset.dataSourceName} · ${columnCount || dataset.columnCount} ${t('datasets.columns')}`
            : undefined
        }
        footer={
          <>
            <span className="modal-note">{t('datasets.saveNotice')}</span>
            {dataset && canDelete ? (
              <Button variant="ghost" className="btn-danger-text" onClick={() => onDelete(dataset)}>
                {t('common.delete')}
              </Button>
            ) : (
              <span />
            )}
            <Button variant="ghost" onClick={onClose} disabled={saving}>
              {t('common.cancel')}
            </Button>
            <Button variant="primary" loading={saving} disabled={!canWrite || blocking} onClick={() => save()}>
              {dataset ? t('common.saveChanges') : t('datasets.new')}
            </Button>
          </>
        }
      >
      <div className="dialog-stack">
          <Tabs
            value={tab}
            onChange={setTab}
            label={t('datasets.tabs')}
            items={[
              { value: 'source', label: t('datasets.tabSource') },
              {
                value: 'columns',
                label: `${t('datasets.tabColumns')}${columnCount ? ` (${columnCount})` : ''}`,
              },
              {
                value: 'measures',
                label: `${t('datasets.tabMeasures')}${measures.length ? ` (${measures.length})` : ''}`,
              },
              { value: 'access', label: t('datasets.tabAccess') },
              { value: 'relations', label: t('datasets.tabRelations') },
            ]}
          />

          {tab === 'source' ? (
            <div className="dataset-form">
              <DatasetImportSection
                target={dataset ? { name: dataset.name, slug: dataset.slug } : null}
                onApply={applyFile}
              />
              <div className="form-row">
                <Field label={t('datasets.name')} htmlFor="dataset-name" error={fields.name}>
                  <Input
                    id="dataset-name"
                    value={name}
                    invalid={Boolean(fields.name)}
                    onChange={(event) => setName(event.target.value)}
                    autoComplete="off"
                  />
                </Field>
                <Field
                  label={t('datasets.slug')}
                  htmlFor="dataset-slug"
                  hint={t('datasets.slugHint')}
                  error={fields.slug}
                >
                  <Input
                    id="dataset-slug"
                    value={slug}
                    invalid={Boolean(fields.slug)}
                    onChange={(event) => setSlug(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </Field>
              </div>

              <div className="form-row">
                {/* Opened inside a space, the form is already in one: the address said so, and a
                    picker here would be a second, quieter answer to the same question. */}
                <Field label={t('datasets.group')} htmlFor="dataset-group" hint={t('datasets.groupHint')}>
                  {homeProp === undefined ? (
                    <Combobox
                      id="dataset-group"
                      value={group}
                      onChange={setGroup}
                      options={[
                        { value: '', label: t('datasets.groupNone') },
                        ...groups.map((one) => ({ value: one.id, label: one.name })),
                      ]}
                    />
                  ) : (
                    <p>{groups.find((one) => one.id === group)?.name ?? t('datasets.groupOwn')}</p>
                  )}
                </Field>
              </div>

              <div className="form-row">
                {/* Kind comes first, and the connection slot never leaves: a table dataset has no
                    connection to pick, so the select is replaced by a sentence of the same size. The
                    row keeps its shape as the choice changes, instead of a field vanishing under the
                    pointer and everything after it moving up. */}
                <Field label={t('datasets.kind')} htmlFor="dataset-kind" error={fields.kind}>
                  <Select
                    id="dataset-kind"
                    value={kind}
                    onChange={(event) => setKind(event.target.value as DatasetKind)}
                  >
                    <option value="physical">{t('datasets.kindPhysical')}</option>
                    <option value="virtual">{t('datasets.kindVirtual')}</option>
                    <option value="table">{t('datasets.kindTable')}</option>
                  </Select>
                </Field>
                <Field
                  label={t('datasets.dataSource')}
                  htmlFor="dataset-source"
                  error={kind === 'table' ? undefined : fields.dataSourceId}
                >
                  {kind === 'table' ? (
                    <Select id="dataset-source" value="" disabled>
                      <option value="">{t('datasets.rowsInPlatform')}</option>
                    </Select>
                  ) : (
                    <Select
                      id="dataset-source"
                      value={dataSourceId}
                      invalid={Boolean(fields.dataSourceId)}
                      onChange={(event) => {
                        setDataSourceId(event.target.value)
                        setSchema('')
                        setTable('')
                      }}
                    >
                      {sources.map((source) => (
                        <option key={source.id} value={source.id}>
                          {source.name}
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>
              </div>

              {kind === 'physical' ? (
                <div className="form-row">
                  <Field label={t('datasets.schema')} htmlFor="dataset-schema" error={fields.schema}>
                    {schemas.length ? (
                      <Select
                        id="dataset-schema"
                        value={schema}
                        invalid={Boolean(fields.schema)}
                        onChange={(event) => {
                          setSchema(event.target.value)
                          setTable('')
                        }}
                      >
                        {/* A connection with a database of its own answers the question by itself;
                            one that spans a cluster has nothing to fall back on, so an empty answer
                            is not on offer. */}
                        {origin?.database ? (
                          <option value="">{t('datasets.schemaDefault')}</option>
                        ) : (
                          <option value="" disabled>
                            {t('datasets.schemaRequired')}
                          </option>
                        )}
                        {schema && !schemas.includes(schema) ? (
                          <option value={schema}>{schema}</option>
                        ) : null}
                        {schemas.map((entry) => (
                          <option key={entry} value={entry}>
                            {entry}
                          </option>
                        ))}
                      </Select>
                    ) : (
                      <Input
                        id="dataset-schema"
                        value={schema}
                        placeholder="public"
                        onChange={(event) => setSchema(event.target.value)}
                        autoComplete="off"
                        spellCheck={false}
                      />
                    )}
                  </Field>
                  <Field label={t('datasets.table')} htmlFor="dataset-table" error={fields.table}>
                    {tablesInSchema.length ? (
                      <Combobox
                        id="dataset-table"
                        value={table}
                        invalid={Boolean(fields.table)}
                        placeholder={t('datasets.tableDefault')}
                        onChange={(next) => {
                          const picked = tablesInSchema.find((entry) => entry.name === next)
                          if (!picked) return
                          setSchema(picked.schema)
                          setTable(picked.name)
                        }}
                        options={[
                          ...(table && !tablesInSchema.some((entry) => entry.name === table)
                            ? [{ value: table, label: table }]
                            : []),
                          ...tablesInSchema.map((entry) => ({
                            value: entry.name,
                            label: schema ? entry.name : `${entry.schema}.${entry.name}`,
                            keywords: entry.schema,
                          })),
                        ]}
                      />
                    ) : (
                      <Input
                        id="dataset-table"
                        value={table}
                        invalid={Boolean(fields.table)}
                        placeholder="orders"
                        onChange={(event) => setTable(event.target.value)}
                        autoComplete="off"
                        spellCheck={false}
                      />
                    )}
                  </Field>
                </div>
              ) : kind === 'table' ? (
                <TableGrid
                  columns={columns}
                  rows={rows}
                  onChange={setRows}
                  onColumns={setColumns}
                  disabled={!canWrite}
                />
              ) : (
                <div className="dataset-fields">
                  <span className="settings-label">{t('datasets.description')}</span>
                  <textarea
                    id="dataset-description"
                    className="text-area"
                    value={description}
                    onChange={(event) => setDescription(event.target.value)}
                    rows={2}
                    spellCheck={false}
                  />
                  <span className="settings-label">{t('datasets.statement')}</span>
                  <div className="sql-editor">
                    {editorLoaded ? (
                      <Editor
                        height="150px"
                        language="sql"
                        theme={dark ? 'vs-dark' : 'light'}
                        value={statement}
                        onChange={(value) => setStatement(value ?? '')}
                        options={{
                          minimap: { enabled: false },
                          lineNumbers: 'on',
                          // Two digits are enough for a dataset query, and the default five leaves a
                          // dead column between the number and the code.
                          lineNumbersMinChars: 2,
                          glyphMargin: false,
                          folding: false,
                          fontSize: 13,
                          scrollBeyondLastLine: false,
                          wordWrap: 'on',
                          automaticLayout: true,
                          // A 150px box does not need a lit current line, and the gutter variant
                          // draws a bright block around the number that reads as a stray input.
                          renderLineHighlight: 'none',
                          overviewRulerLanes: 0,
                          hideCursorInOverviewRuler: true,
                          scrollbar: {
                            verticalScrollbarSize: 8,
                            horizontalScrollbarSize: 8,
                            useShadows: false,
                          },
                        }}
                      />
                    ) : (
                      <div className="sql-editor-loading" />
                    )}
                  </div>
                </div>
              )}

              {/* The bounds sit by the preview rather than by the name: they are what running the
                  query costs, and the preview is where that cost is discovered. A local table costs
                  nothing to read — it issues no query — so it sets none of them. */}
              {kind === 'table' ? null : (
              <div className="form-row">
                <Field
                  label={t('datasets.queryTimeout')}
                  htmlFor="dataset-timeout"
                  error={fields.queryTimeoutSeconds}
                >
                  <Input
                    id="dataset-timeout"
                    inputMode="numeric"
                    value={queryTimeout}
                    invalid={Boolean(fields.queryTimeoutSeconds)}
                    placeholder={t('datasets.queryTimeoutPlaceholder')}
                    onChange={(event) => setQueryTimeout(event.target.value)}
                    autoComplete="off"
                  />
                </Field>
                <Field
                  label={t('datasets.answerTtl')}
                  htmlFor="dataset-ttl"
                  error={fields.answerTtlSeconds}
                >
                  <Input
                    id="dataset-ttl"
                    inputMode="numeric"
                    value={answerTtl}
                    invalid={Boolean(fields.answerTtlSeconds)}
                    placeholder={t('datasets.answerTtlPlaceholder')}
                    onChange={(event) => setAnswerTtl(event.target.value)}
                    autoComplete="off"
                  />
                </Field>
                <Field
                  label={t('datasets.refresh')}
                  htmlFor="dataset-refresh"
                  error={fields.refreshSeconds}
                >
                  <Input
                    id="dataset-refresh"
                    inputMode="numeric"
                    value={refresh}
                    invalid={Boolean(fields.refreshSeconds)}
                    placeholder={t('datasets.refreshPlaceholder')}
                    onChange={(event) => setRefresh(event.target.value)}
                    autoComplete="off"
                  />
                </Field>
              </div>
              )}

              {/* Preview runs the dataset on its connection. A local table has none, so there is
                  nothing to run it on until it is saved and read back through a question. */}
              {kind === 'table' ? null : (
                <div>
                  <Button
                    variant="primary"
                    size="sm"
                    loading={previewing}
                    disabled={!canReadSource}
                    onClick={runPreview}
                  >
                    {previewing ? t('datasets.previewing') : t('datasets.previewRun')}
                  </Button>
                </div>
              )}

              {/* Last on the tab, and stated as a language rather than a switch: it is the one the
                  columns' names and descriptions are written in, and what a reader whose own
                  language has none falls back to. Not "content language": that is the switch inside
                  a column, this is which language it falls back to. */}
              <div className="form-row">
                <Field
                  label={t('datasets.defaultLanguage')}
                  htmlFor="dataset-locale"
                  hint={t('datasets.defaultLanguageHint')}
                  error={fields.defaultLocale}
                >
                  <Select
                    id="dataset-locale"
                    value={defaultLocale}
                    invalid={Boolean(fields.defaultLocale)}
                    onChange={(event) => setDefaultLocale(event.target.value as Locale)}
                  >
                    {locales.map((language) => (
                      <option key={language} value={language}>
                        {catalogs[language].name}
                      </option>
                    ))}
                  </Select>
                </Field>
              </div>

            </div>
          ) : null}

          {tab === 'columns' ? (
            <>
              {fields.columns ? (
                <p className="form-warning" role="alert">
                  {fields.columns}
                </p>
              ) : null}
            <ColumnTable
              hint={kind === 'table' ? t('datasets.columnsFromFile') : undefined}
              columns={columns}
              expanded={expanded}
              reading={reading}
              canReadSource={canReadSource}
              contentLocale={contentLocale}
              defaultLocale={defaultLocale}
              onChange={updateColumn}
              onContentLocale={setContentLocale}
              onExpand={setExpanded}
              onRead={readColumns}
              onAdd={() =>
                setColumns((current) => [
                  ...current,
                  {
                    name: '',
                    nativeType: '',
                    dataType: 'text',
                    expression: '',
                    temporal: false,
                    filterable: true,
                    dimension: true,
                    aggregatable: false,
                    allowMapKeys: false,
                    format: {},
                    description: {},
                    tags: [],
                    position: current.length,
                    derived: true,
                  },
                ])
              }
              onRemove={(index) =>
                setColumns((current) => current.filter((_, at) => at !== index))
              }
            />
            </>
          ) : null}

          {tab === 'measures' ? (
            <MeasureTable
              measures={measures}
              expanded={measureExpanded}
              contentLocale={contentLocale}
              defaultLocale={defaultLocale}
              onChange={updateMeasure}
              onContentLocale={setContentLocale}
              onExpand={setMeasureExpanded}
              onAdd={() =>
                setMeasures((current) => [
                  ...current,
                  { name: '', expression: '', description: {}, tags: [], position: current.length },
                ])
              }
              onRemove={(index) =>
                setMeasures((current) => current.filter((_, at) => at !== index))
              }
            />
          ) : null}

          {tab === 'relations' ? (
            dataset ? (
              <DatasetRelations datasetID={dataset.id} canWrite={canWrite} />
            ) : (
              <p className="dataset-relations-note">{t('datasets.relationsNeedSaved')}</p>
            )
          ) : null}

          {tab === 'access' ? (
            <div className="dataset-form">
              {/* Which tables may read this one, next to who may; both are declarations about
                  reach, and a dimension's owner cannot name the fact tables that come later. */}
              <div className="settings-row">
                <span className="settings-label">{t('datasets.openToJoin')}</span>
                <span className="settings-control">
                  <Toggle
                    checked={openToJoin}
                    onChange={setOpenToJoin}
                    label={t('datasets.openToJoin')}
                  />
                </span>
              </div>
              <div className="settings-row">
                <span className="settings-label">{t('datasets.access')}</span>
                <span className="settings-control">
                  <Toggle
                    checked={restricted}
                    onChange={(next) => {
                      setRestricted(next)
                      setGrantsTouched(true)
                    }}
                    label={t('datasets.access')}
                  />
                </span>
              </div>
              {restricted ? (
                <div className="grant-chips">
                  {grants.map((grant, index) => (
                    <span
                      key={`${grant.principalType}:${grant.principalId || `new-${index}`}`}
                      className="access-chip"
                    >
                      {grant.principalId ? (
                        grant.name || grant.principalId
                      ) : (
                        <select
                          className="chip-select"
                          value=""
                          autoFocus
                          aria-label={t('datasets.addPerson')}
                          onChange={(event) => pickGrant(index, event.target.value)}
                        >
                          <option value="">{t('datasets.pickPerson')}</option>
                          {principals.map((item) => (
                            <option key={item.key} value={item.key}>
                              {item.label}
                            </option>
                          ))}
                        </select>
                      )}
                      <button
                        type="button"
                        className="chip-remove"
                        aria-label={t('datasets.remove')}
                        onClick={() => {
                          setGrants((current) => current.filter((_, at) => at !== index))
                          setGrantsTouched(true)
                        }}
                      >
                        ×
                      </button>
                    </span>
                  ))}
                  <IconButton label={t('datasets.addPerson')} onClick={addGrant}>
                    <PlusIcon size={14} />
                  </IconButton>
                </div>
              ) : null}
            </div>
          ) : null}

          {error ? <p className="form-error">{error}</p> : null}
        </div>
      </Modal>

      <Modal
        open={previewOpen}
        onClose={() => setPreviewOpen(false)}
        size="xl"
        title={t('datasets.previewTitle')}
        description={
          preview ? `${preview.rowCount} ${t('datasets.previewRows')} · ${preview.elapsedMs}ms` : undefined
        }
        footer={
          <Button variant="ghost" onClick={() => setPreviewOpen(false)}>
            {t('common.close')}
          </Button>
        }
      >
        {preview ? (
          <div className="table-card">
            <div className="table-scroll">
              <table className="table">
                <thead>
                  <tr>
                    {preview.columns.map((column) => (
                      <th key={column}>{column}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {preview.rows.map((row, index) => (
                    <tr key={index}>
                      {row.map((cell, at) => (
                        <td key={at} className="mono">
                          {cell === null || cell === undefined ? '—' : String(cell)}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : null}
        {preview?.truncated ? <p className="muted">{t('datasets.previewTruncated')}</p> : null}
      </Modal>

    </>
  )
}
