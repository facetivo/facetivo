import { useLayoutEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useParams, useSearchParams } from 'react-router-dom'
import { Button, Field, IconButton, Input, Modal, Select, Spinner } from '@console/components/ui'
import { useIconHint } from '@console/components/IconHints'
import { ChevronLeftIcon, SettingsIcon } from '@console/components/icons'
import { SQLText } from '@console/components/sql/SQLText'
import { SQLWorkbench } from '@console/components/sql/SQLWorkbench'
import type { SQLDialect } from '@console/components/sql/statement'
import { useI18n, type MessageKey } from '@console/i18n'
import { adminApi as api, ApiError } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { DataSource, DataSourceTable, SQLRunPolicy } from '@console/types'
import './sql-catalog.css'

function quote(engine: string, name: string) {
  const delimiter = engine === 'postgresql' ? '"' : '`'
  return delimiter + name.replaceAll(delimiter, delimiter + delimiter) + delimiter
}

export function DataSourceSQLPage() {
  const { dataSourceId = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const location = useLocation()
  const listSearch = location.state?.dataSourceListSearch
  const list = { pathname: '/datasources', search: typeof listSearch === 'string' ? listSearch : '' }
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const allowed = can('data:datasources:query')
  const source = useQuery({
    queryKey: ['datasource', dataSourceId],
    enabled: allowed && Boolean(dataSourceId),
    queryFn: () => api.dataSource(dataSourceId),
  })
  if (!allowed) return <p role="alert">{t('error.forbidden')}</p>
  if (source.isPending) return <Spinner />
  if (source.isError) return <p role="alert">{errorText(source.error)}</p>
  return <DataSourceSQL key={dataSourceId} source={source.data.dataSource} runID={params.get('run') ?? ''} list={list}
    onRun={(id) => setParams({ run: id }, { state: location.state })} />
}

function DataSourceSQL({ source, runID, list, onRun }: {
  source: DataSource; runID: string; list: { pathname: string; search: string }; onRun: (id: string) => void
}) {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const backLabel = t('datasources.backToList')
  const backHint = useIconHint(backLabel)
  const [schema, setSchema] = useState('')
  const [filter, setFilter] = useState('')
  const [table, setTable] = useState<DataSourceTable>()
  const [publish, setPublish] = useState('')
  const [policyOpen, setPolicyOpen] = useState(false)
  const schemas = useQuery({ queryKey: ['raw-sql-schemas', source.id],
    queryFn: () => api.sqlCatalog<DataSourceTable>(source.id), staleTime: 60_000 })
  const defaultSchema = source.engine === 'postgresql' ? 'public' : source.database
  const schemaName = schema || schemas.data?.items.find((one) => one.name === defaultSchema)?.name || schemas.data?.items[0]?.name || ''
  const tables = useQuery({ queryKey: ['raw-sql-tables', source.id, schemaName], enabled: Boolean(schemaName),
    queryFn: () => api.sqlCatalog<DataSourceTable>(source.id, { schema: schemaName }), staleTime: 60_000 })
  const qualified = (item: DataSourceTable) => [item.schema, item.name].filter(Boolean).map((part) => quote(source.engine, part)).join('.')
  // The server accepts schema.name relative to the connection's configured catalog.
  const columns = useQuery({ queryKey: ['raw-sql-columns', source.id, table?.schema, table?.name], enabled: Boolean(table),
    queryFn: () => api.sqlCatalog<{ name: string; type: string }>(source.id, {
      table: [table!.schema, table!.name].filter(Boolean).join('.'),
    }), staleTime: 60_000 })
  const visibleTables = (tables.data?.items ?? []).filter((one) => !filter || one.name.toLowerCase().includes(filter.toLowerCase()))
  const tableList = useRef<HTMLUListElement>(null)
  useLayoutEffect(() => {
    const list = tableList.current
    if (!list || !table) return
    // Selecting a table shortens the list. Resizing it reflows the names above
    // the selection. Scroll only the list, leaving the editor and page in place.
    const revealTable = () => {
      const row = list.querySelector('[aria-pressed="true"]')
      if (!row || !list.clientHeight) return
      const box = list.getBoundingClientRect()
      const item = row.getBoundingClientRect()
      if (item.top < box.top || item.height > box.height) list.scrollTop += item.top - box.top
      else if (item.bottom > box.bottom) list.scrollTop += item.bottom - box.bottom
    }
    revealTable()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(revealTable)
    observer.observe(list)
    return () => observer.disconnect()
  }, [table, filter])
  const completions = [
    ...(tables.data?.items ?? []).map((one) => ({ label: one.name, text: qualified(one), detail: one.type })),
    ...(columns.data?.items ?? []).map((one) => ({ label: one.name, text: quote(source.engine, one.name), detail: one.type })),
  ]
  return <>
    <SQLWorkbench title={t('sql.adminTitle')} showTitle={false} scopeKey={`admin:${source.id}`} runID={runID} openRun={onRun}
      target={<><Link to={list} state={{ sqlSourceId: source.id }} className="icon-btn" aria-label={backLabel} {...backHint}><ChevronLeftIcon size={16} /></Link>
        <strong className="sql-workbench-source" title={source.name}>{source.name}</strong>
        <span className="muted sql-workbench-source" title={source.catalog || undefined}>{t(`dialect.${source.engine}` as MessageKey)}{source.catalog ? ` · ${source.catalog}` : ''}</span>
        {can('data:datasources:update') ? <IconButton type="button" label={t('sql.policy')} aria-haspopup="dialog"
          onClick={() => setPolicyOpen(true)}><SettingsIcon size={16} /></IconButton> : null}
      </>}
      dialect={source.engine as SQLDialect} canRun={source.enabled} script={source.engine === 'postgresql'} completions={completions}
      actions={can('data:datasets:create') ? (statement, empty) => <Button size="sm" disabled={empty} onClick={() => setPublish(statement())}>{t('datasources.sqlSaveDataset')}</Button> : undefined}
      api={{ submit: (input) => api.submitSQLRun(source.id, input), list: (cursor) => api.listSQLRuns({ dataSourceId: source.id, cursor }),
        run: api.sqlRun, result: api.sqlResult, cancel: api.cancelSQLRun }}
      catalog={(insert) => <div className="sql-source-catalog">
        <Field label={t('sql.schema')}>
          <Select value={schemaName} title={schemaName || undefined} onChange={(event) => { setSchema(event.target.value); setTable(undefined) }}>
            {!schemaName ? <option value="">{t('sql.schema')}</option> : null}
            {schemas.data?.items.map((one) => <option value={one.name} key={one.name}>{one.name}</option>)}
          </Select>
        </Field>
        <Input aria-label={t('sql.filterTables')} placeholder={t('sql.filterTables')} value={filter} onChange={(event) => setFilter(event.target.value)} />
        {schemas.isPending || tables.isFetching ? <Spinner /> : null}
        {schemas.isError || tables.isError ? <p role="alert" className="field-error">{errorText(schemas.error ?? tables.error)}</p> : null}
        <ul className="sql-workbench-object-list" ref={tableList}>{visibleTables.map((one) => <li key={qualified(one)}>
          <button type="button" aria-pressed={table?.name === one.name} onClick={() => setTable(one)} title={qualified(one)}>
            <SQLText>{one.name}</SQLText>
          </button>
        </li>)}</ul>
        {table ? <section key={table.name}>
          <h3><SQLText>{table.name}</SQLText></h3>
          <Button size="sm" onClick={() => insert(qualified(table))}>{t('sql.insertReference')}</Button>
          {columns.isFetching ? <Spinner /> : columns.isError ? <p role="alert" className="field-error">{errorText(columns.error)}</p> : null}
          <ul>{columns.data?.items.map((one) => <li key={one.name}>
            <button type="button" onClick={() => insert(quote(source.engine, one.name))} title={one.type}>
              <SQLText>{one.name}</SQLText>
            </button>
          </li>)}</ul>
        </section> : null}
      </div>} />
    {publish ? <PublishSQL source={source} statement={publish} close={() => setPublish('')} /> : null}
    {policyOpen ? <ConnectionPolicy sourceId={source.id} close={() => setPolicyOpen(false)} /> : null}
  </>
}

const policyFields = [
  { key: 'concurrency', label: 'sql.policyConcurrency', max: 6 },
  { key: 'queueTimeoutSeconds', label: 'sql.policyQueue', max: 1800 },
  { key: 'executionTimeoutSeconds', label: 'sql.policyExecution', max: 1800 },
] as const

function ConnectionPolicy({ sourceId, close }: { sourceId: string; close: () => void }) {
  const { t, errorText, fieldText } = useI18n()
  const queryClient = useQueryClient()
  const key = ['sql-policy', sourceId]
  const policy = useQuery({ queryKey: key, queryFn: () => api.sqlPolicy(sourceId) })
  const [draft, setDraft] = useState<Partial<SQLRunPolicy>>({})
  const value = policy.data ? { ...policy.data.policy, ...draft } : undefined
  const save = useMutation({
    mutationFn: (values: SQLRunPolicy) => api.saveSQLPolicy(sourceId, values),
    onSuccess: (result) => { queryClient.setQueryData(key, result); close() },
  })
  const fields = fieldText(save.error)
  const valid = value && policyFields.every(({ key, max }) => Number.isInteger(value[key]) && value[key] >= 1 && value[key] <= max)
  return <Modal open title={t('sql.policy')} description={t('sql.policyHint')} size="sm" onClose={close} footer={<>
    <Button variant="ghost" onClick={close}>{t('common.cancel')}</Button>
    <Button variant="primary" loading={save.isPending} disabled={!valid} onClick={() => {
      if (valid && value) save.mutate(value)
    }}>{t('common.save')}</Button>
  </>}>
    <div className="dialog-stack">
      {policy.isPending ? <Spinner /> : policy.isError ? <p role="alert" className="field-error">
        {errorText(policy.error)} <Button size="sm" onClick={() => void policy.refetch()}>{t('common.retry')}</Button>
      </p> : policyFields.map(({ key, label, max }) => <Field key={key} label={t(label)} error={fields[key]}>
        <Input type="number" min={1} max={max} value={value?.[key] || ''}
          onChange={(event) => setDraft({ ...draft, [key]: Number(event.target.value) })} />
      </Field>)}
      {save.isError && !Object.keys(fields).length ? <p role="alert" className="field-error">{errorText(save.error)}</p> : null}
    </div>
  </Modal>
}

function PublishSQL({ source, statement, close }: { source: DataSource; statement: string; close: () => void }) {
  const { t, errorText, fieldText } = useI18n()
  const { push } = useToast()
  const queryClient = useQueryClient()
  const [name, setName] = useState(`${source.name} SQL`)
  const makeSlug = (text: string) => text.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 40)
  const [slug, setSlug] = useState(makeSlug(name))
  const [domainId, setDomain] = useState('')
  const domains = useQuery({ queryKey: ['dataset-domains', 'admin'], queryFn: api.listDatasetDomains })
  const save = useMutation({
    mutationFn: async () => {
      const { columns } = await api.suggestDatasetColumns({ dataSourceId: source.id, kind: 'virtual', statement })
      return api.createDataset({ name: name.trim(), slug: slug.trim(), domainId, dataSourceId: source.id,
        kind: 'virtual', statement, columns, measures: [] })
    },
    onSuccess: ({ dataset }) => {
      push('success', t('datasources.sqlSaved'), dataset.slug)
      void queryClient.invalidateQueries({ queryKey: ['datasets'] })
      void queryClient.invalidateQueries({ queryKey: ['dataset-domains'] })
      close()
    },
  })
  const fields = fieldText(save.error)
  return <Modal open title={t('datasources.sqlSaveTitle')} description={t('datasources.sqlSaveHint')}
    size="md" onClose={close} footer={<>
      <Button variant="ghost" onClick={close}>{t('common.cancel')}</Button>
      <Button variant="primary" loading={save.isPending} disabled={!name.trim() || !slug.trim() || !domains.isSuccess} onClick={() => save.mutate()}>{t('common.save')}</Button>
    </>}>
    <div className="dialog-stack">
      <pre className="sql-publish-statement">{statement}</pre>
      <Field label={t('datasets.name')} error={fields.name}><Input value={name} onChange={(event) => {
        if (!slug || slug === makeSlug(name)) setSlug(makeSlug(event.target.value))
        setName(event.target.value)
      }} /></Field>
      <Field label={t('datasets.slug')} error={fields.slug}><Input value={slug} onChange={(event) => setSlug(event.target.value)} /></Field>
      <Field label={t('datasets.domain')} error={fields.domainId}>
        <Select value={domainId} onChange={(event) => setDomain(event.target.value)}>
          <option value="">{t('datasets.standalone')}</option>
          {domains.data?.items.filter((item) => item.dataSourceId === source.id).map((item) => (
            <option value={item.id} key={item.id}>{item.name}</option>
          ))}
        </Select>
      </Field>
      {domains.isError ? <p className="field-error" role="alert">{errorText(domains.error)}</p> : null}
      {save.isError ? <p className="field-error" role="alert">
        {fields.statement || fields.columns || (save.error instanceof ApiError ? save.error.message : errorText(save.error))}
      </p> : null}
    </div>
  </Modal>
}
