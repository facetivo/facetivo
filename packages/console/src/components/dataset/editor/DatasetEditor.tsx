import { PlayIcon, PlusIcon, UploadIcon } from '@console/components/icons'
import { Button, Combobox, Field, IconButton, Input, Modal, Select, Tabs, Toggle } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { press } from '@console/lib/analytics'
import { DatasetImportSection, mergeColumns } from '../transfer/DatasetPort'
import { expressionProblem, nameProblem, slugProblem, timeProblem } from '../../../lib/validation'
import type { DatasetFile, MergeMode } from '../transfer/DatasetPort'
import { isLocale, type Locale } from '@console/i18n/locales'
import { useContentLanguage } from '@console/state/contentLanguage'
import { ApiError, adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type {
  DataSource,
  Dataset,
  DatasetColumn,
  DatasetDomain,
  DatasetKind,
  DatasetMeasure,
  DatasetPreview,
  DatasetResultMode,
  DatasourceGrant,
} from '@console/types'
import Editor from '@monaco-editor/react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Fragment, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { ColumnTable } from './ColumnTable'
import { timeFormat } from '../fields/fieldMetadata'
import { TableGrid } from './TableGrid'
import { MeasureTable } from './MeasureTable'
import { ExpressionBuilder } from './ExpressionBuilder'

type Tab = 'source' | 'columns' | 'measures' | 'access'

// A field that is wrong on another tab is a field nobody sees, so these decide where to look.
const SOURCE_FIELDS = [
  'slug',
  'name',
  'dataSourceId',
  'domainId',
  'kind',
  'table',
  'shardKeys',
  'schema',
  'catalog',
  'statement',
  'defaultLocale',
]

// Monaco is a megabyte of editor. The dialog pulls it in when it is opened on a query, so the
// console's first load does not carry it; `loader.config` runs inside that module, which is why
// the editor is only rendered after this resolves.
let editorReady: Promise<unknown> | null = null
const loadEditor = () => (editorReady ??= import('../../../lib/monaco'))

/**
 * One dataset: where it comes from, what its columns mean, what its measures are, who may ask.
 *
 * The columns are a table because that is what they are — one row per column, one column per fact,
 * read down a column at a glance. What does not fit in a row (the query, which can be pages long)
 * opens in a drawer instead of stretching the form around it.
 */
// Initialize time interpretation when it is missing without overwriting published formats.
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
  return { ...node, format: timeFormat(node, node.dataType === 'number' ? 'epoch' : 'layout') }
}

function mergeDiscoveredColumns(current: (DatasetColumn & { derived?: boolean })[], discovered: DatasetColumn[], rebindTable = false) {
  const names = new Set(discovered.map((column) => column.name))
  const matching = rebindTable ? current.filter((column) => column.derived || column.expression || names.has(column.name)) : current
  return mergeColumns(matching, discovered, 'merge', 'discovery').columns
    .map((column) => withTimeKind({ ...column, derived: column.derived ?? Boolean(column.expression) }))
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

// Drivers return nested values either as JSON text or as decoded arrays and objects.
function previewCell(value: unknown) {
  if (value === null || value === undefined) return '—'
  const text = typeof value === 'object' ? JSON.stringify(value) : String(value)
  if (!text.startsWith('[') && !text.startsWith('{')) return text
  // Prefer breaks between entries. Keep large payloads as a single text node.
  if (text.length > 2048) return text
  return text.split(',').map((part, index) => (
    <Fragment key={index}>{index > 0 && <>,<wbr /></>}{part}</Fragment>
  ))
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
  domains,
  initialDomainId,
}: {
  open: boolean
  dataset: Dataset | null
  sources: DataSource[]
  domains?: DatasetDomain[]
  initialDomainId?: string
  onClose: () => void
  onSaved: () => void
  onDelete: (dataset: Dataset) => void
  /** Page-level write access still requires the create or update capability. */
  canWrite?: boolean
  canDelete?: boolean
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
  const [tab, setTab] = useState<Tab>('source')
  const tabsId = useId()
  const view = useRef<HTMLDivElement>(null)
  const [importOpen, setImportOpen] = useState(false)
  useLayoutEffect(() => {
    if (view.current) view.current.scrollTop = 0
  }, [open, tab, importOpen])
  const identity = dataset?.id ?? 'new'
  const [editorIdentity, setEditorIdentity] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [sourceId, setDataSourceId] = useState('')
  const [domainId, setDomainId] = useState('')
  const selectedDomain = domains?.find((one) => one.id === domainId)
  const dataSourceId = selectedDomain?.dataSourceId ?? sourceId
  const [kind, setKind] = useState<DatasetKind>('physical')
  // Rows of a table dataset, edited in the grid and sent as the content of the definition.
  const [rows, setRows] = useState<unknown[][]>([])
  const [schema, setSchema] = useState('')
  const [catalog, setCatalog] = useState('')
  const [table, setTable] = useState('')
  const sharding = selectedDomain?.sharding
  const routed = kind === 'physical' && sharding !== undefined
  const logicalTables = Object.keys(sharding?.tables ?? {}).sort()
  const [statement, setStatement] = useState('')
  const [editingStatement, setEditingStatement] = useState(false)
  const [description, setDescription] = useState('')
  // The language the columns' display names are written in. It is what a reader whose own language
  // has no name for a column falls back to, so it is a language and not a switch.
  const [defaultLocale, setDefaultLocale] = useState<Locale>(locale)
  const contentLocale = useContentLanguage() ?? defaultLocale
  const [enabled, setEnabled] = useState(true)
  const [restricted, setRestricted] = useState(false)
  const [resultMode, setResultMode] = useState<DatasetResultMode>('detail')
  // Kept as the text somebody typed rather than as a number, because an empty box and a zero are
  // different answers here: empty is "whatever the platform says", and zero would be a wall clock
  // that refuses every statement.
  const [queryTimeout, setQueryTimeout] = useState('')
  const [answerTtl, setAnswerTtl] = useState('')
  const [refresh, setRefresh] = useState('')
  // Which group the dataset is filed in. Empty is a legitimate answer: its maker's own, offered
  // everywhere they work, which is what a dataset described before groups existed already is.
  // A column is either a fact about the source or a value this dataset computes. Only the second
  // has a name and an expression of its own; the first has the name the table gave it, and letting
  // somebody retype that is how a dataset stops matching its table.
  const [columns, setColumns] = useState<(DatasetColumn & { derived?: boolean })[]>([])
  const [measures, setMeasures] = useState<DatasetMeasure[]>([])
  const [grants, setGrants] = useState<DatasourceGrant[]>([])
  const [grantsTouched, setGrantsTouched] = useState(false)

  const origin = sources.find((source) => source.id === dataSourceId)
  const supportsCatalog = origin?.engine === 'starrocks'
  const catalogOverride = supportsCatalog && kind === 'physical' ? catalog.trim() : ''
  const hasDefaultSchema = !catalogOverride && origin?.engine !== 'postgresql' && Boolean(origin?.database)
  const hasTableSchema = Boolean(schema) || hasDefaultSchema
  const browseSource = open && editorIdentity === identity && kind === 'physical' && !routed && canReadSource && Boolean(origin?.slug)
  const catalogQuery = useQuery({
    queryKey: ['datasource-catalogs', origin?.slug],
    queryFn: () => api.dataSourceCatalogs(origin!.slug),
    enabled: browseSource && supportsCatalog,
    staleTime: 60_000,
    retry: false,
  })
  const catalogNames = catalogQuery.data?.items ?? []
  const schemaQuery = useQuery({
    queryKey: ['datasource-schemas', origin?.slug, catalogOverride],
    queryFn: () => api.dataSourceSchemas(origin!.slug, catalogOverride || undefined),
    enabled: browseSource,
    staleTime: 60_000,
    retry: false,
  })
  const schemas = useMemo(
    () => canReadSource ? (schemaQuery.data?.items ?? []).map((entry) => entry.name).filter(Boolean).sort() : [],
    [canReadSource, schemaQuery.data],
  )
  const tableQuery = useQuery({
    queryKey: ['datasource-tables', origin?.slug, catalogOverride, schema],
    queryFn: () => api.dataSourceTables(origin!.slug, { catalog: catalogOverride || undefined, schema: schema || undefined }),
    enabled: browseSource && hasTableSchema,
    staleTime: 60_000,
    retry: false,
  })
  const tablesInSchema = canReadSource ? tableQuery.data?.items ?? [] : []

  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [reading, setReading] = useState(false)
  const [editorLoaded, setEditorLoaded] = useState(false)
  const [measureExpanded, setMeasureExpanded] = useState<number | null>(null)
  const [preview, setPreview] = useState<DatasetPreview | null>(null)
  const [previewOpen, setPreviewOpen] = useState(false)
  const [previewing, setPreviewing] = useState(false)
  const savingRef = useRef(false)
  const sessionRef = useRef(0)
  const sourceReadRef = useRef(0)
  const lastAutoReadRef = useRef<DatasetColumn[] | undefined>(undefined)
  const initializedRef = useRef<string | null>(null)
  const savedDatasetRef = useRef<Dataset | null>(null)

  // A file fills this row: its columns and measures replace or merge with what is on screen, and
  // nothing is written until Save. Columns it does not mention stay, because a file about two
  // columns is not a statement that the other ten are gone.
  const applyFile = (file: DatasetFile, mode: MergeMode) => {
    if (!canWrite || savingRef.current || reading) return
    const merged = mergeColumns(columns, file.dataset.columns, mode)
    setColumns(merged.columns.map((column) => withTimeKind({
      ...column, derived: Boolean(column.expression),
    })))
    // A file without measures says nothing about them; clearing this row's would be an inference
    // the file did not make, and the one thing nobody expects an import to do.
    if (file.dataset.measures.length > 0) setMeasures(file.dataset.measures)
    // The rows are what a table dataset is; a file that carries none leaves what this one holds.
    if ((dataset ? kind : file.dataset.kind) === 'table' && file.dataset.rows) {
      const positions = new Map(file.dataset.columns.map((column, index) => [column.name, index]))
      setRows(file.dataset.rows.map((row) => merged.columns.map((column) => {
        const index = positions.get(column.name)
        return index === undefined ? null : row[index] ?? null
      })))
    }
    if (!description.trim()) setDescription(file.dataset.description)
    if (!dataset) {
      // Creating: the file also decides what kind of dataset this is, and its query.
      setKind(file.dataset.kind)
      setStatement(file.dataset.statement)
      if (file.dataset.resultMode) {
        setResultMode(file.dataset.resultMode)
      }
      if (isLocale(file.dataset.defaultLocale)) {
        setDefaultLocale(file.dataset.defaultLocale)
      }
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
    queryKey: ['dataset', 'management', dataset?.id],
    queryFn: () => api.dataset(dataset!.id, { management: '1' }),
    enabled: open && Boolean(dataset),
    staleTime: Number.POSITIVE_INFINITY,
  })

  const pickingGrant = open && tab === 'access' && restricted && canWrite && grants.some((grant) => !grant.principalId)
  const userQuery = useInfiniteQuery({
    queryKey: ['users', 'dataset-grant-picker'],
    queryFn: ({ pageParam }) => api.listUsers({ page: pageParam, pageSize: 100 }),
    initialPageParam: 1,
    getNextPageParam: (last) => last.page * last.pageSize < last.total ? last.page + 1 : undefined,
    enabled: pickingGrant,
  })
  const groupQuery = useInfiniteQuery({
    queryKey: ['groups', 'dataset-grant-picker'],
    queryFn: ({ pageParam }) => api.listGroups({ page: pageParam, pageSize: 100 }),
    initialPageParam: 1,
    getNextPageParam: (last) => last.page * last.pageSize < last.total ? last.page + 1 : undefined,
    enabled: pickingGrant,
  })
  const grantQuery = useQuery({
    queryKey: ['dataset-grants', dataset?.id],
    queryFn: () => api.datasetGrants(dataset!.id),
    enabled: open && Boolean(dataset) && restricted,
  })
  const formDisabled = !canWrite || saving || reading || Boolean(dataset && !detailQuery.data)
  const accessDisabled = formDisabled || Boolean(dataset && restricted && !grantQuery.data)
  const firstShardTable = routed && Object.hasOwn(sharding.tables ?? {}, table) ? sharding.tables?.[table]?.[0] : undefined
  const columnSource = firstShardTable ? {
    dataSourceId: firstShardTable.dataSourceId, kind, catalog: firstShardTable.catalog,
    schema: firstShardTable.schema || firstShardTable.database, table: firstShardTable.table,
  } : kind === 'physical' && !routed && table ? {
    dataSourceId, kind, catalog: catalogOverride || undefined, schema, table,
  } : kind === 'virtual' && statement.trim() ? { dataSourceId, kind, statement } : null
  const published = detailQuery.data?.dataset
  const sourceChanged = !dataset || Boolean(published && (
    published.kind !== kind || (routed ? (
      published.shardRoute?.tables[0]?.dataSourceId !== firstShardTable?.dataSourceId ||
      published.shardRoute?.tables[0]?.database !== firstShardTable?.database ||
      published.shardRoute?.tables[0]?.schema !== firstShardTable?.schema ||
      published.shardRoute?.tables[0]?.catalog !== firstShardTable?.catalog ||
      published.shardRoute?.tables[0]?.table !== firstShardTable?.table
    ) : published.dataSourceId !== dataSourceId || Boolean(published.shardRoute)) ||
    (kind === 'physical' && !routed && ((published.catalog ?? '') !== catalogOverride || published.schema !== schema || published.table !== table)) ||
    (kind === 'virtual' && published.statement.trim() !== statement.trim())
  ))
  const canDescribe = canReadSource && Boolean(columnSource && (firstShardTable || origin))
  const autoDescribe = open && editorIdentity === identity && canWrite && canDescribe && sourceChanged &&
    (kind !== 'virtual' || tab !== 'source' || !editingStatement)
  const autoColumns = useQuery({
    queryKey: ['dataset-source-columns', columnSource],
    queryFn: ({ signal }) => api.suggestDatasetColumns(columnSource!, signal),
    enabled: autoDescribe,
    staleTime: 60_000,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const autoReading = autoDescribe && autoColumns.isLoading
  const columnsError = autoDescribe && autoColumns.isError ? errorText(autoColumns.error) : ''
  const canSave = !formDisabled && !accessDisabled && !autoReading

  useEffect(() => {
    sessionRef.current += 1
    sourceReadRef.current += 1
    lastAutoReadRef.current = undefined
    setEditorIdentity(null)
    setReading(false)
    setPreviewing(false)
    setPreviewOpen(false)
    initializedRef.current = null
    savedDatasetRef.current = null
  }, [open, dataset?.id])

  useEffect(() => {
    if (!open) return
    if (initializedRef.current === identity || (dataset && !detailQuery.data)) return
    initializedRef.current = identity
    setEditorIdentity(identity)
    savedDatasetRef.current = null
    const full = detailQuery.data?.dataset ?? dataset
    setName(full?.name ?? '')
    setSlug(full?.slug ?? '')
    setDataSourceId(full?.dataSourceId ?? sources[0]?.id ?? '')
    setDomainId(full ? full.domainId ?? '' : initialDomainId ?? '')
    setKind(full?.kind ?? 'physical')
    setRows(full?.rows ?? [])
    setSchema(full?.schema ?? '')
    setCatalog(full?.catalog ?? '')
    setTable(full?.table ?? '')
    setStatement(full?.statement ?? '')
    setEditingStatement(false)
    setDescription(full?.description ?? '')
    // A dataset nobody has written display names for yet is written in the language this person is
    // reading the console in, which is the language they will type a name in.
    setDefaultLocale(isLocale(full?.defaultLocale) ? full.defaultLocale : locale)
    // The rows open in the language the content is declared to be in, not the one this person
    // happens to read: opening an English dataset in Chinese would show an empty name box while the
    // real header sat one tab away.
    setEnabled(full?.enabled ?? true)
    setRestricted(full?.restricted ?? false)
    setResultMode(full?.resultMode ?? 'detail')
    setQueryTimeout(full?.queryTimeoutSeconds ? String(full.queryTimeoutSeconds) : '')
    setAnswerTtl(full?.answerTtlSeconds ? String(full.answerTtlSeconds) : '')
    setRefresh(full?.refreshSeconds ? String(full.refreshSeconds) : '')
    setColumns((full?.columns ?? []).map((column) => withTimeKind({
      ...column,
      derived: Boolean(column.expression),
    })))
    setMeasures(full?.measures ?? [])
    setGrants([])
    setGrantsTouched(false)
    setTab('source')
    setImportOpen(false)
    setMeasureExpanded(null)
    setFields({})
    setError('')
    // Initialize once per opening; background refreshes and save cache updates must not overwrite unsaved input.
  }, [open, identity, dataset, detailQuery.data, initialDomainId, locale, sources])

  useEffect(() => {
    if (!open || kind !== 'virtual' || editorLoaded) return
    void loadEditor().then(() => setEditorLoaded(true))
  }, [open, kind, editorLoaded])

  useEffect(() => {
    const discovered = autoColumns.data?.columns
    if (!autoDescribe || !discovered || discovered === lastAutoReadRef.current) return
    lastAutoReadRef.current = discovered
    setColumns((current) => mergeDiscoveredColumns(current, discovered, kind === 'physical'))
  }, [autoColumns.data, autoDescribe, kind])

  useEffect(() => {
    if (!open || !grantQuery.data || grantsTouched) return
    setGrants(grantQuery.data.grants)
  }, [open, dataset?.id, detailQuery.data, grantQuery.data, grantsTouched])

  const principals = useMemo(() => {
    const users = (userQuery.data?.pages.flatMap((page) => page.items) ?? []).map((user) => ({
      key: `user:${user.id}`,
      label: user.name,
    }))
    const groups = (groupQuery.data?.pages.flatMap((page) => page.items) ?? []).map((group) => ({
      key: `group:${group.id}`,
      label: group.name,
    }))
    return [...users, ...groups]
  }, [userQuery.data, groupQuery.data])

  // Whatever makes a column a time — ticking it, reading it from the source — also decides how it is
  // stored, so the default encoding is recorded at that moment rather than left for the save to guess.
  const updateColumn = (index: number, patch: Partial<DatasetColumn>) => {
    if (formDisabled || savingRef.current) return
    setColumns((current) =>
      current.map((column, at) => (at === index ? withTimeKind({ ...column, ...patch }) : column)),
    )
  }

  // The same rules the server checks, asked here so the button says "not yet" instead of the dialog
  // saying "no" after a round trip. The server still decides; this only stops an obvious mistake.
  const slugIssue = slugProblem(slug)
  const durationIssue = (value: string, max: number) =>
    value.trim() && (!/^\d+$/.test(value.trim()) || Number(value) > max) ? t('validation.seconds', { max }) : undefined
  const timeoutIssue = durationIssue(queryTimeout, 3600)
  const ttlIssue = durationIssue(answerTtl, 86400)
  const refreshIssue = durationIssue(refresh, 86400)
  const blocking = (() => {
    if (!name.trim() || slugIssue) return true
    if (kind !== 'table' && (timeoutIssue || ttlIssue || refreshIssue)) return true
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
    if (formDisabled || savingRef.current) return
    setMeasures((current) =>
      current.map((measure, at) => (at === index ? { ...measure, ...patch } : measure)),
    )
  }

  const runPreview = async () => {
    if (!canReadSource || previewing || savingRef.current || routed) return
    const session = sessionRef.current
    press('dataset.preview')
    setPreviewing(true)
    setError('')
    try {
      const result = await api.previewDataset({
        dataSourceId,
        kind,
        catalog: catalogOverride || undefined,
        schema: kind === 'physical' ? schema : undefined,
        table: kind === 'physical' ? table : undefined,
        statement: kind === 'virtual' ? statement : undefined,
      })
      if (session !== sessionRef.current) return
      setPreview(result)
      setPreviewOpen(true)
    } catch (err) {
      if (session === sessionRef.current) setError(errorText(err))
    } finally {
      if (session === sessionRef.current) setPreviewing(false)
    }
  }

  const readColumns = async () => {
    if (!canDescribe || !columnSource || autoReading || formDisabled || savingRef.current) return
    const request = ++sourceReadRef.current
    setReading(true)
    setError('')
    try {
      const result = autoDescribe
        ? (await autoColumns.refetch({ throwOnError: true })).data!
        : await api.suggestDatasetColumns(columnSource)
      if (request !== sourceReadRef.current) return
      // Reading the source says what the table has; it does not say what the dataset means, and it
      // is not a rewrite: every column keeps its place, a calculated column is untouched (the
      // source cannot describe it), a column the source no longer returns stays where it was, and
      // only genuinely new columns are appended. The bin is the only thing that removes one.
      setColumns((current) => mergeDiscoveredColumns(current, result.columns))
      push('info', t('datasets.readColumns'), t('datasets.readSchemaHint'))
    } catch (err) {
      if (request === sourceReadRef.current) setError(errorText(err))
    } finally {
      if (request === sourceReadRef.current) setReading(false)
    }
  }

  // The chip is the picker: adding one puts an empty chip in the list with the choice inside it,
  // instead of asking for a choice in one place and showing its result in another.
  const addGrant = () => {
    if (accessDisabled || savingRef.current) return
    setGrants((current) => [...current, { principalType: 'user', principalId: '', name: '' }])
  }

  const pickGrant = (index: number, key: string) => {
    if (!key || accessDisabled || savingRef.current) return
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
    if (!canSave || blocking || savingRef.current) return
    savingRef.current = true
    setSaving(true)
    setFields({})
    setError('')
    const payload = {
      slug,
      name,
      dataSourceId: kind === 'table' || routed ? '' : dataSourceId,
      domainId,
      kind,
      catalog: routed ? '' : catalogOverride,
      schema: kind === 'physical' && !routed ? schema : '',
      table: kind === 'physical' ? table : '',
      statement: kind === 'virtual' ? statement : '',
      // Rows travel with the definition: a table dataset is its columns and its content, and a save
      // that left the rows out would mean "empty it".
      rows: kind === 'table' ? rows : undefined,
      description,
      defaultLocale: contentLocale,
      enabled,
      restricted,
      resultMode,
      // Zero is what "no override" travels as: the server turns it into nothing, so clearing the
      // box is how somebody takes a bound off a dataset.
      // A local table issues no query, so it carries none of the costs of one: the fields are hidden
      // for it, and a dataset that used to be a table does not keep a bound it can no longer show.
      queryTimeoutSeconds: kind === 'table' || queryTimeout.trim() === '' ? 0 : Number(queryTimeout),
      answerTtlSeconds: kind === 'table' || answerTtl.trim() === '' ? 0 : Number(answerTtl),
      refreshSeconds: kind === 'table' || refresh.trim() === '' ? 0 : Number(refresh),
      columns: columns.map(columnForSave),
      measures,
    }
    try {
      press(dataset ? 'dataset.update' : 'dataset.create')
      const target = savedDatasetRef.current ?? detailQuery.data?.dataset ?? dataset
      const saved = target
        ? await api.updateDataset(target.id, { ...payload, expectedVersion: target.version })
        : await api.createDataset(payload)
      savedDatasetRef.current = saved.dataset
      queryClient.setQueryData(['dataset', 'management', saved.dataset.id], saved)
      if (restricted && grantsTouched) {
        const selected = grants.filter((grant) => grant.principalId)
        await api.setDatasetGrants(saved.dataset.id, selected)
        queryClient.setQueryData(['dataset-grants', saved.dataset.id], { grants: selected })
      }
      push('success', dataset ? t('datasets.saved') : t('datasets.created'), saved.dataset.name)
      onSaved()
    } catch (err) {
      if (err instanceof ApiError && Object.keys(err.fields).length > 0) {
        setFields(fieldText(err))
        const wrong = Object.keys(err.fields)
        if (wrong.some((key) => SOURCE_FIELDS.includes(key) || key.startsWith('shardRoute'))) setTab('source')
        if (wrong.some((key) => key === 'columns' || key.startsWith('columns['))) setTab('columns')
        if (wrong.some((key) => key === 'measures' || key.startsWith('measures['))) setTab('measures')
        if (wrong.includes('grants')) setTab('access')
        if (wrong.includes('resultMode')) setTab('access')
      } else {
        setError(errorText(err))
      }
    } finally {
      savingRef.current = false
      setSaving(false)
    }
  }

  return (
    <>
      <Modal
        open={open}
        onClose={() => { if (!savingRef.current) onClose() }}
        busy={saving}
        size="xl"
        title={dataset ? name || dataset.name : t('datasets.new')}
        description={dataset?.dataSourceName}
        footer={
          <>
            <span className="modal-note">{t('datasets.saveNotice')}</span>
            {dataset && canDelete ? (
              <Button variant="ghost" className="btn-danger-text" disabled={saving} onClick={() => onDelete(dataset)}>
                {t('common.delete')}
              </Button>
            ) : null}
            <Button variant="ghost" onClick={onClose} disabled={saving}>
              {t('common.cancel')}
            </Button>
            <Button variant="primary" loading={saving} disabled={!canSave || blocking} onClick={() => save()}>
              {dataset ? t('common.saveChanges') : t('datasets.new')}
            </Button>
          </>
        }
      >
        <div className="dataset-editor-nav">
          <Tabs id={tabsId}
            value={tab}
            onChange={(next) => {
              setEditingStatement(false)
              setImportOpen(false)
              setTab(next)
            }}
            label={t('datasets.tabs')}
            items={[
              { value: 'source', label: t('datasets.tabSource') },
              { value: 'columns', label: t('datasets.tabColumns') },
              { value: 'measures', label: t('datasets.tabMeasures') },
              { value: 'access', label: t('datasets.tabAccess') },
            ]}
          />
          {tab === 'source' ? <div className="dataset-editor-tools">
            <IconButton type="button" label={t('datasets.importFromFile')} aria-expanded={importOpen}
              disabled={formDisabled} onClick={() => setImportOpen(!importOpen)}>
              <UploadIcon size={16} />
            </IconButton>
            {kind !== 'table' && !routed ? (
              <Button type="button" size="sm" icon={<PlayIcon size={14} />} loading={previewing}
                disabled={!canDescribe || saving || Boolean(dataset && !detailQuery.data)} onClick={runPreview}>
                {previewing ? t('datasets.previewing') : t('datasets.previewRun')}
              </Button>
            ) : null}
          </div> : null}
        </div>
        <div className="dataset-editor-view" ref={view} role="tabpanel" id={`${tabsId}-panel-${tab}`}
          aria-labelledby={`${tabsId}-tab-${tab}`}>
          {tab === 'source' ? (
            <div className="dataset-form">
              <DatasetImportSection
                open={importOpen}
                target={dataset ? { name: dataset.name, slug: dataset.slug } : null}
                onApply={(file, mode) => { applyFile(file, mode); setImportOpen(false) }}
                disabled={formDisabled}
              />
              <div className="form-row">
                <Field label={t('datasets.name')} htmlFor="dataset-name" error={fields.name}>
                  <Input disabled={formDisabled}
                    id="dataset-name" required
                    value={name}
                    invalid={Boolean(fields.name)}
                    onChange={(event) => setName(event.target.value)}
                    autoComplete="off"
                  />
                </Field>
                <Field
                  label={t('datasets.slug')}
                  htmlFor="dataset-slug"
                  help={t('datasets.slugHint')}
                  error={fields.slug} validation={slugIssue ? t(slugIssue) : undefined}
                >
                  <Input disabled={formDisabled}
                    id="dataset-slug" required
                    value={slug}
                    invalid={Boolean(fields.slug)}
                    onChange={(event) => setSlug(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </Field>
              </div>

              {domains ? <Field label={t('datasets.domain')} htmlFor="dataset-domain" error={fields.domainId}
                help={!domainId ? t('datasets.standaloneHint') : undefined}
                hint={dataset && domainId !== (dataset.domainId ?? '') ? t('datasets.domainMembershipNotice') : undefined}>
                <Select id="dataset-domain" value={domainId} disabled={formDisabled} onChange={(event) => {
                  const next = domains.find((one) => one.id === event.target.value)
                  if (!next) setDataSourceId(dataSourceId)
                  if (next && next.dataSourceId !== dataSourceId || next?.kind === 'sharded' || routed) {
                    setCatalog('')
                    setSchema('')
                    setTable('')
                  }
                  if (next?.kind === 'sharded' && kind === 'virtual') setKind('physical')
                  setDomainId(event.target.value)
                }}>
                  <option value="">{t('datasets.standalone')}</option>
                  {domains.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}
                </Select>
              </Field> : null}
              <div className="form-row">
                <Field label={t('datasets.kind')} htmlFor="dataset-kind" error={fields.kind}>
                  <Select disabled={formDisabled}
                    id="dataset-kind"
                    value={kind}
                    onChange={event => setKind(event.target.value as DatasetKind)}
                  >
                    <option value="physical">{t('datasets.kindPhysical')}</option>
                    <option value="virtual" disabled={selectedDomain?.kind === 'sharded'}>{t('datasets.kindVirtual')}</option>
                    <option value="table">{t('datasets.kindTable')}</option>
                  </Select>
                </Field>
                {routed ? <Field label={t('datasets.shardLogicalTable')} htmlFor="dataset-table"
                  error={fields.table || fields['shardRoute.tables'] || fields['shardRoute.script']}>
                  <Select id="dataset-table" value={table} disabled={formDisabled}
                    onChange={event => setTable(event.target.value)}>
                    <option value="">{t('datasets.shardSelectLogicalTable')}</option>
                    {logicalTables.map(name => <option key={name} value={name}>{name}</option>)}
                  </Select>
                </Field> : null}
                {!routed ? <Field
                  label={t('datasets.dataSource')}
                  htmlFor="dataset-source"
                  error={kind === 'table' ? undefined : fields.dataSourceId}
                >
                  {kind === 'table' ? (
                    <Select id="dataset-source" value="" disabled>
                      <option value="">{t('datasets.rowsInPlatform')}</option>
                    </Select>
                  ) : (
                    <Select disabled={formDisabled || Boolean(selectedDomain)}
                      id="dataset-source"
                      value={dataSourceId}
                      invalid={Boolean(fields.dataSourceId)}
                      onChange={(event) => {
                        setDataSourceId(event.target.value)
                        setCatalog('')
                        setSchema('')
                        setTable('')
                      }}
                    >
                      {!dataSourceId ? <option value="">{t('datasets.shardSelectSource')}</option> : null}
                      {sources.map((source) => (
                        <option key={source.id} value={source.id}>
                          {resourceLabel(source)}
                        </option>
                      ))}
                    </Select>
                  )}
                </Field> : null}
              </div>

              {kind === 'physical' && !routed && supportsCatalog ? (
                <Field label={t('datasource.catalog')} htmlFor="dataset-catalog"
                  error={fields.catalog || (catalogQuery.isError ? errorText(catalogQuery.error) : undefined)}
                  hint={catalogQuery.isLoading ? t('datasets.catalogLoading') : undefined}>
                  <Select id="dataset-catalog" value={catalogOverride} disabled={formDisabled || !canReadSource || !catalogQuery.data}
                    invalid={Boolean(fields.catalog)} onChange={(event) => {
                      setCatalog(event.target.value)
                      setSchema('')
                      setTable('')
                    }}>
                    <option value="">{origin?.catalog ? t('datasets.catalogDefaultNamed', { name: origin.catalog }) : t('datasets.catalogDefault')}</option>
                    {catalogOverride && !catalogNames.includes(catalogOverride) ? <option value={catalogOverride}>{catalogOverride}</option> : null}
                    {catalogNames.map((entry) => <option key={entry} value={entry}>{entry}</option>)}
                  </Select>
                </Field>
              ) : null}

              {routed ? null : kind === 'physical' ? (
                <div className="form-row">
                  <Field label={t('datasets.schema')} htmlFor="dataset-schema"
                    error={fields.schema || (schemaQuery.isError ? errorText(schemaQuery.error) : undefined)}
                    hint={schemaQuery.isLoading ? t('datasets.schemasLoading') : undefined}>
                    <Select disabled={formDisabled || !canReadSource || !schemaQuery.data}
                      id="dataset-schema" value={schema} invalid={Boolean(fields.schema)}
                      onChange={(event) => {
                        setSchema(event.target.value)
                        setTable('')
                      }}>
                      <option value="" disabled={!hasDefaultSchema}>
                        {hasDefaultSchema ? t('datasets.schemaDefault', { name: origin?.database ?? '' }) : t('datasets.schemaRequired')}
                      </option>
                      {schema && !schemas.includes(schema) ? <option value={schema}>{schema}</option> : null}
                      {schemas.map((entry) => <option key={entry} value={entry}>{entry}</option>)}
                    </Select>
                  </Field>
                  <Field label={t('datasets.table')} htmlFor="dataset-table"
                    error={fields.table || (tableQuery.isError ? errorText(tableQuery.error) : undefined)}
                    hint={tableQuery.isLoading ? t('datasets.tablesLoading') : undefined}>
                    <Combobox disabled={formDisabled || !canReadSource || !hasTableSchema || !tableQuery.data}
                      id="dataset-table" value={table} invalid={Boolean(fields.table)}
                      placeholder={t('datasets.tableDefault')}
                      onChange={(next) => {
                        const picked = tablesInSchema.find((entry) => entry.name === next)
                        if (!picked) return
                        setSchema(picked.schema)
                        setTable(picked.name)
                      }}
                      options={[
                        ...(table && !tablesInSchema.some((entry) => entry.name === table) ? [{ value: table, label: table }] : []),
                        ...tablesInSchema.filter((entry) => entry.name).map((entry) => ({
                          value: entry.name, label: entry.name,
                        })),
                      ]}
                    />
                  </Field>
                </div>
              ) : kind === 'table' ? (
                <TableGrid
                  columns={columns}
                  rows={rows}
                  onChange={setRows}
                  onColumns={setColumns}
                  disabled={formDisabled}
                />
              ) : (
                <div className="dataset-fields">
                  <span className="settings-label">{t('datasets.description')}</span>
                  <textarea disabled={formDisabled}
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
                        onChange={(value) => {
                          setStatement(value ?? '')
                          setEditingStatement(true)
                        }}
                        onMount={(editor) => {
                          editor.onDidBlurEditorWidget(() => setEditingStatement(false))
                        }}
                        options={{
                          readOnly: formDisabled,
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

              {routed ? <Field label={t('datasets.shardKeys')}
                error={fields.shardKeys} hint={t('datasets.shardInherited')}>
                <code>{sharding.keys.join(', ')}</code>
              </Field> : null}

              {kind === 'table' ? null : (
              <div className="form-row dataset-query-options">
                <Field
                  label={t('datasets.queryTimeout')}
                  htmlFor="dataset-timeout"
                  error={fields.queryTimeoutSeconds} validation={timeoutIssue}
                >
                  <Input disabled={formDisabled}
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
                  error={fields.answerTtlSeconds} validation={ttlIssue}
                >
                  <Input disabled={formDisabled}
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
                  error={fields.refreshSeconds} validation={refreshIssue}
                >
                  <Input disabled={formDisabled}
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

              {autoReading ? <span className="muted" role="status">{t('datasets.readingColumns')}</span> : null}
              {columnsError && !error ? <p className="field-error" role="alert">{columnsError}</p> : null}

              {routed ? <p className="field-hint">{t('datasets.shardKeysPreview')}</p> : null}
            </div>
          ) : null}

          {tab === 'columns' || tab === 'measures' ? Object.entries(fields)
            .filter(([field]) => field.startsWith(`${tab}[`))
            .map(([field, message]) => <p className="form-warning" key={field} role="alert">{field} · {message}</p>) : null}

          {tab === 'columns' ? (
            <>
              {fields.columns ? (
                <p className="form-warning" role="alert">
                  {fields.columns}
                </p>
              ) : null}
            {columnsError && !error ? <p className="field-error" role="alert">{columnsError}</p> : null}
            <ColumnTable
              hint={kind === 'table' ? t('datasets.columnsFromFile') : undefined}
              columns={columns}
              disabled={formDisabled}
              reading={reading || autoReading}
              canReadSource={canDescribe && !autoReading}
              defaultLocale={contentLocale}
              onChange={updateColumn}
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
            <>
            <p className="field-hint">{t('datasets.globalScope')}</p>
            {!formDisabled ? <ExpressionBuilder columns={columns} defaultLocale={contentLocale} kind="measure" local={kind === 'table'}
              percentiles={kind !== 'table' && Boolean(origin && ['postgresql', 'starrocks', 'clickhouse'].includes(origin.engine))}
              occupied={[...columns, ...measures].map((one) => one.name)}
              onApply={(formula) => {
                setMeasures([...measures, { ...formula, description: {}, tags: [], position: measures.length }])
                setMeasureExpanded(measures.length)
              }} /> : null}
            <MeasureTable
              measures={measures}
              legacyMeasures={(detailQuery.data?.dataset ?? dataset)?.measures?.filter((one) => one.bindExpression === false)}
              disabled={formDisabled}
              expanded={measureExpanded}
              defaultLocale={contentLocale}
              onChange={updateMeasure}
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
            </>
          ) : null}

          {tab === 'access' ? (
            <div className="dataset-form">
              <Field label={t('datasets.resultMode')} htmlFor="dataset-result-mode" error={fields.resultMode}
                hint={resultMode === 'aggregate' ? t('datasets.aggregateOnlyHint') : undefined}>
                <Select id="dataset-result-mode" disabled={formDisabled} value={resultMode}
                  onChange={(event) => setResultMode(event.target.value === 'aggregate' ? 'aggregate' : 'detail')}>
                  <option value="detail">{t('datasets.allowDetail')}</option>
                  <option value="aggregate">{t('datasets.aggregateOnly')}</option>
                </Select>
              </Field>
              <div className="settings-row">
                <span className="settings-label">{t('datasets.access')}</span>
                <span className="settings-control">
                  <Toggle disabled={accessDisabled}
                    checked={restricted}
                    onChange={(next) => {
                      setRestricted(next)
                      setGrantsTouched(true)
                    }}
                    label={t('datasets.access')}
                  />
                </span>
              </div>
              {restricted && selectedDomain ? <p className="field-hint">{t('datasets.inheritsDomainAccess', { name: selectedDomain.name })}</p> : null}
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
                        <Combobox
                          key={accessDisabled ? 'disabled' : 'editable'}
                          className="chip-select"
                          value=""
                          disabled={accessDisabled}
                          placeholder={t('datasets.pickPerson')}
                          aria-label={t('datasets.addPerson')}
                          onChange={(key) => pickGrant(index, key)}
                          options={principals.map((item) => ({ value: item.key, label: item.label }))}
                        />
                      )}
                      <button
                        type="button"
                        className="chip-remove"
                        disabled={accessDisabled}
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
                  <IconButton label={t('datasets.addPerson')} onClick={addGrant} disabled={accessDisabled}>
                    <PlusIcon size={14} />
                  </IconButton>
                  {pickingGrant && (userQuery.hasNextPage || groupQuery.hasNextPage) ? (
                    <Button variant="ghost" size="sm" disabled={accessDisabled}
                      loading={userQuery.isFetchingNextPage || groupQuery.isFetchingNextPage}
                      onClick={() => {
                        if (userQuery.hasNextPage) void userQuery.fetchNextPage()
                        if (groupQuery.hasNextPage) void groupQuery.fetchNextPage()
                      }}>
                      {t('common.loadMore')}
                    </Button>
                  ) : null}
                  {pickingGrant && (userQuery.error || groupQuery.error) ? (
                    <p className="field-error" role="alert">{errorText(userQuery.error ?? groupQuery.error)}</p>
                  ) : null}
                  {grantQuery.error ? <p className="field-error" role="alert">{errorText(grantQuery.error)}</p> : null}
                </div>
              ) : null}
            </div>
          ) : null}

          {detailQuery.error ? <p className="form-error" role="alert">{errorText(detailQuery.error)}</p> : null}
          {error ? <p className="form-error" role="alert">{error}</p> : null}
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
            <div className="table-scroll dataset-preview">
              <table className="table">
                <thead>
                  <tr>
                    {preview.columns.map((column) => (
                      <th key={column} scope="col">{column}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {preview.rows.map((row, index) => (
                    <tr key={index}>
                      {row.map((cell, at) => (
                        <td key={at} className="mono">
                          {previewCell(cell)}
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
