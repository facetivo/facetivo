import { useEffect, useId, useMemo, useRef, useState, type CSSProperties } from 'react'
import { useQuery } from '@tanstack/react-query'
import { PanelResize, useContainerWidth, usePanelResize } from '@console/components/PanelResize'
import { SQLText } from '@console/components/sql/SQLText'
import { CodeField } from '@console/components/editor/CodeField'
import { CheckIcon, ChevronDownIcon, DatabaseIcon, PlusIcon, SchemaIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { Button, Combobox, Drawer, Field, IconButton, Input, Modal, Select, Toggle } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { ApiError, adminApi as api } from '@console/lib/api'
import type { DataSource, DatasetDomainSharding, DatasetShardCoordinate, DatasetShardRoute, DatasetShardTable } from '@console/types'
import './dataset-shard-routing.css'

const noTables: DatasetShardTable[] = []

export function DatasetDomainShardRouting({ tab, panelId, sources, sourceIds, sharding, errors, disabled, canBrowse, onChange, onSourceIdsChange }: {
  tab: 'general' | 'tables' | 'routing'
  panelId: string
  sources: DataSource[]
  sourceIds: string[]
  sharding: DatasetDomainSharding
  errors: Record<string, string>
  disabled: boolean
  canBrowse: boolean
  onChange: (sharding: DatasetDomainSharding) => void
  onSourceIdsChange: (ids: string[]) => void
}) {
  const { t } = useI18n()
  const id = useId()
  const addTableButton = useRef<HTMLButtonElement>(null)
  const newTableInput = useRef<HTMLInputElement>(null)
  const addSourceButton = useRef<HTMLButtonElement>(null)
  const allowlistHeading = useRef<HTMLHeadingElement>(null)
  const [logicalTable, setLogicalTable] = useState('')
  const [newTable, setNewTable] = useState('')
  const [addingTable, setAddingTable] = useState(false)
  const [addingSource, setAddingSource] = useState(false)
  const [pendingSourceRemoval, setPendingSourceRemoval] = useState<{ id: string; name: string; count: number }>()
  const [pickerSourceId, setPickerSourceId] = useState('')
  const [sample, setSample] = useState('')
  const [collapsedSources, setCollapsedSources] = useState<string[]>([])
  const groups = sharding.tables ?? {}
  const groupNames = Object.keys(groups).sort()
  const hasTables = groupNames.length > 0
  const mappings = useContainerWidth<HTMLDivElement>()
  const tablesResize = usePanelResize({
    storageKey: 'facetivo.admin.width.logical-tables', availableWidth: mappings.width,
    initialWidth: mappings.width * 0.3, minWidth: 144, maxWidth: 360, contentMinWidth: 288,
  })
  const currentTable = Object.hasOwn(groups, logicalTable) ? logicalTable : groupNames[0] ?? ''
  const allowed = Object.hasOwn(groups, currentTable) ? groups[currentTable] : noTables
  const allTables = Object.values(groups).flat()
  const remainingSources = sources.filter(source => source.enabled && !sourceIds.includes(source.id))
  const pickerSource = sources.find(source => source.id === pickerSourceId)
  const tableName = newTable.trim()
  const canAddTable = /^[\p{L}_][\p{L}\p{Nd}_ -]{0,63}$/u.test(tableName) && !Object.hasOwn(groups, tableName)
  const sourceOptions = remainingSources.map(source => ({ value: source.id, label: resourceLabel(source), keywords: source.slug }))
  const sourceChoiceId = `${id}-source`

  useEffect(() => {
    if (tab === 'tables' && addingTable) newTableInput.current?.focus()
  }, [addingTable, tab])

  const addLogicalTable = () => {
    if (disabled || !canAddTable) return
    onChange({ ...sharding, tables: { ...groups, [tableName]: [] } })
    setLogicalTable(tableName)
    setNewTable('')
    setAddingTable(false)
    requestAnimationFrame(() => {
      const next = !sourceIds.length && canBrowse && remainingSources.length ? addSourceButton.current : allowlistHeading.current
      next?.focus()
    })
  }

  const cancelLogicalTable = () => {
    setAddingTable(false)
    setNewTable('')
    addTableButton.current?.focus()
  }

  const removeLogicalTable = () => {
    const remaining = { ...groups }
    delete remaining[currentTable]
    onChange({ ...sharding, tables: remaining })
    setLogicalTable('')
    requestAnimationFrame(() => {
      if (addTableButton.current) addTableButton.current.focus()
      else newTableInput.current?.focus()
    })
  }

  const addSource = (id: string) => {
    if (disabled || !remainingSources.some(source => source.id === id)) return
    onSourceIdsChange([...sourceIds, id])
    setAddingSource(false)
    setCollapsedSources(previous => previous.filter(sourceId => sourceId !== id))
    requestAnimationFrame(() => document.getElementById(`${sourceChoiceId}-${id}`)?.focus())
  }

  const removeSource = (id: string) => {
    onSourceIdsChange(sourceIds.filter(sourceId => sourceId !== id))
    onChange({ ...sharding, tables: Object.fromEntries(Object.entries(groups)
      .map(([name, rows]) => [name, rows.filter(table => table.dataSourceId !== id)])) })
    setPendingSourceRemoval(undefined)
    requestAnimationFrame(() => {
      const button = addSourceButton.current
      if (button && !button.disabled) button.focus()
      else allowlistHeading.current?.focus()
    })
  }

  const setTables = (tables: DatasetShardTable[]) =>
    onChange({ ...sharding, tables: { ...groups, [currentTable]: tables } })

  if (tab === 'routing') return <ShardRouteRules panelId={panelId} sharding={sharding} logicalTables={groupNames}
    currentTable={currentTable} setLogicalTable={setLogicalTable} allowed={allowed}
    sample={sample} onSampleChange={setSample} errors={errors} disabled={disabled} onChange={onChange} />

  if (tab !== 'tables') return <>
    <div role="tabpanel" hidden id={`${panelId}-panel-tables`} aria-labelledby={`${panelId}-tab-tables`} />
    <div role="tabpanel" hidden id={`${panelId}-panel-routing`} aria-labelledby={`${panelId}-tab-routing`} />
  </>

  return <>
    <div className="dataset-shard-mappings" ref={mappings.ref}
      style={{ '--tables-width': `${tablesResize.width}px` } as CSSProperties}
      role="tabpanel" id={`${panelId}-panel-tables`} aria-labelledby={`${panelId}-tab-tables`}>
      {errors['shardRoute.tables'] ? <p className="dataset-shard-mappings__error field-error" role="alert">{errors['shardRoute.tables']}</p> : null}
      {hasTables ? <nav id={`${id}-tables`} className="dataset-shard-mappings__tables" aria-label={t('datasets.domainTabTables')}>
        <div className="dataset-shard-heading">
          <h3>{t('datasets.domainTabTables')}</h3>
          <IconButton ref={addTableButton} type="button" label={t('datasets.shardAddLogicalTable')} disabled={disabled}
            aria-expanded={addingTable} onClick={() => addingTable ? cancelLogicalTable() : setAddingTable(true)}><PlusIcon size={16} /></IconButton>
        </div>
        <ul className="dataset-shard-logical-list">
          {groupNames.map(name => <li key={name}>
            <button type="button" aria-pressed={!addingTable && name === currentTable}
              onClick={() => { setLogicalTable(name); setAddingTable(false) }}>
              <SchemaIcon size={15} />
              <span><SQLText>{name}</SQLText></span>
              <span className="dataset-shard-count" aria-label={t('datasets.shardTableCount', { count: groups[name].length })}>{groups[name].length}</span>
            </button>
          </li>)}
        </ul>
      </nav> : null}
      {hasTables ? <PanelResize resize={tablesResize} controls={`${id}-tables`}
        label={t('workbench.layout.resizePanel', { name: t('datasets.domainTabTables') })} /> : null}

      {!hasTables || addingTable ? (
        <form className="dataset-shard-add-table" data-first={!hasTables || undefined} aria-labelledby={`${id}-add-table`}
          onSubmit={event => { event.preventDefault(); addLogicalTable() }}
          onKeyDown={event => {
            if (event.key !== 'Escape' || !hasTables) return
            event.preventDefault()
            event.stopPropagation()
            cancelLogicalTable()
          }}>
          <div className="dataset-shard-heading"><h3 id={`${id}-add-table`}>{t('datasets.shardAddLogicalTable')}</h3></div>
          <Field label={t('datasets.shardNewLogicalTable')} htmlFor={`${id}-new-table`}
            hint={t('datasets.shardCreateTableHelp')}
            validation={tableName && !canAddTable ? t('datasets.shardLogicalNameProblem') : undefined}>
            <Input ref={newTableInput} id={`${id}-new-table`} name="logicalTable" placeholder="orders" value={newTable} disabled={disabled}
              autoComplete="off" spellCheck={false} onChange={event => setNewTable(event.target.value)} />
          </Field>
          <div className="dataset-shard-add-table__actions">
            {hasTables ? <Button type="button" variant="ghost" onClick={cancelLogicalTable}>{t('common.cancel')}</Button> : null}
            <Button type="submit" disabled={disabled || !canAddTable}>{t('datasets.shardAdd')}</Button>
          </div>
        </form>
      ) : <section className="dataset-shard-mappings__allowlist" aria-labelledby={`${id}-allowlist`}>
          <div className="dataset-shard-heading">
            <div>
              <h3 ref={allowlistHeading} tabIndex={-1} id={`${id}-allowlist`}><SQLText>{currentTable}</SQLText></h3>
              <p className="field-hint">{t('datasets.shardPhysicalTables')}</p>
            </div>
            <IconButton type="button" label={t('datasets.shardRemoveLogicalTable')} disabled={disabled} onClick={removeLogicalTable}>
              <TrashIcon size={15} />
            </IconButton>
          </div>
          <div className="dataset-shard-heading">
            <h4>{t('datasets.shardSources')}</h4>
            {canBrowse && (remainingSources.length > 0 || sourceIds.length === 0) ? <Button ref={addSourceButton} type="button" size="sm" variant="ghost"
              icon={<PlusIcon size={14} />} disabled={disabled || !remainingSources.length} aria-expanded={addingSource}
              aria-controls={addingSource ? sourceChoiceId : undefined}
              onClick={() => {
                setAddingSource(!addingSource)
                if (!addingSource) requestAnimationFrame(() => document.getElementById(sourceChoiceId)?.focus())
              }}>{t('datasets.shardAddSource')}</Button> : null}
          </div>
          {addingSource ? <Field label={t('datasets.shardSelectSource')} hideLabel htmlFor={sourceChoiceId}>
            <Combobox id={sourceChoiceId} value="" options={sourceOptions} disabled={disabled || !sourceOptions.length}
              placeholder={t('datasets.shardSelectSource')} onChange={addSource} />
          </Field> : null}
          {sourceIds.length ? <ul className="dataset-shard-sources">
            {sourceIds.map((sourceId, index) => {
              const source = sources.find(one => one.id === sourceId)
              const name = source?.name || allTables.find(table => table.dataSourceId === sourceId)?.datasource || sourceId
              const rows = allowed.filter(table => table.dataSourceId === sourceId)
              const namespaces = new Map<string, DatasetShardTable[]>()
              for (const table of rows) {
                const namespace = namespaceOf(table)
                const existing = namespaces.get(namespace)
                if (existing) existing.push(table)
                else namespaces.set(namespace, [table])
              }
              const expanded = !collapsedSources.includes(sourceId)
              const bodyId = `${id}-source-${index}`
              return <li key={sourceId}>
                <div className="dataset-shard-source-row">
                  <button type="button" className="dataset-shard-source-row__identity" aria-expanded={expanded} aria-controls={bodyId}
                    onClick={() => setCollapsedSources(previous => expanded ? [...previous, sourceId] : previous.filter(entry => entry !== sourceId))}>
                    <ChevronDownIcon size={14} className="dataset-shard-chevron" aria-hidden="true" />
                    <DatabaseIcon size={16} />
                    <span><strong><SQLText>{name}</SQLText></strong>{source?.slug && source.slug !== name ? <small><SQLText>{source.slug}</SQLText></small> : null}</span>
                  </button>
                  <span className="dataset-shard-count" aria-label={t('datasets.shardTableCount', { count: rows.length })}>{rows.length}</span>
                  {canBrowse && source ? <Button id={`${sourceChoiceId}-${sourceId}`} type="button" size="sm" variant="secondary"
                    aria-label={t('datasets.shardConfigureSourceNamed', { name })} disabled={disabled || !source.enabled}
                    onClick={() => setPickerSourceId(sourceId)}>{t('datasets.shardConfigureSource')}</Button> : null}
                  <IconButton type="button" label={t('datasets.shardRemoveSource', { name })} disabled={disabled}
                    onClick={() => {
                      const count = allTables.filter(table => table.dataSourceId === sourceId).length
                      if (count) setPendingSourceRemoval({ id: sourceId, name, count })
                      else removeSource(sourceId)
                    }}><TrashIcon size={14} /></IconButton>
                </div>
                <div id={bodyId} hidden={!expanded} className="dataset-shard-namespaces">
                  {rows.length ? [...namespaces].map(([namespace, tables]) => <div key={namespace} className="dataset-shard-namespace">
                    <h5><SchemaIcon size={14} />{namespace}</h5>
                    <ul>
                      {tables.map(table => <li key={addressOf(table)}>
                        <span><SQLText>{table.table}</SQLText></span>
                        <IconButton type="button" label={t('datasets.shardRemoveTable', { table: addressOf(table) })} disabled={disabled}
                          onClick={() => setTables(allowed.filter(item => item !== table))}><TrashIcon size={13} /></IconButton>
                      </li>)}
                    </ul>
                  </div>) : <p className="field-hint">{t('datasets.shardNoAllowedTables')}</p>}
                </div>
              </li>
            })}
          </ul> : <p className="dataset-shard-empty field-hint">{t(remainingSources.length ? 'datasets.shardNoSources' : 'datasets.shardNoAvailableSources')}</p>}
          {pickerSource ? <ShardTablePicker key={pickerSource.id} source={pickerSource} logicalTable={currentTable}
            allowed={allowed} onApply={tables => {
              setTables(tables)
              setCollapsedSources(previous => previous.filter(entry => entry !== pickerSource.id))
              setPickerSourceId('')
            }} onClose={() => setPickerSourceId('')} /> : null}
          {pendingSourceRemoval ? <Modal open size="sm" title={t('datasets.shardRemoveSourceAction')}
            description={t('datasets.shardRemoveSourceConfirm', pendingSourceRemoval)}
            onClose={() => setPendingSourceRemoval(undefined)} footer={<>
              <Button type="button" variant="ghost" onClick={() => setPendingSourceRemoval(undefined)}>{t('common.cancel')}</Button>
              <Button type="button" variant="danger" onClick={() => removeSource(pendingSourceRemoval.id)}>
                {t('datasets.shardRemoveSourceAction')}
              </Button>
            </>} /> : null}
        </section>}
    </div>
    <div role="tabpanel" hidden id={`${panelId}-panel-routing`} aria-labelledby={`${panelId}-tab-routing`} />
  </>
}

function ShardTablePicker({ source, logicalTable, allowed, onApply, onClose }: {
  source: DataSource
  logicalTable: string
  allowed: DatasetShardTable[]
  onApply: (tables: DatasetShardTable[]) => void
  onClose: () => void
}) {
  const { t, errorText } = useI18n()
  const id = useId()
  const [draft, setDraft] = useState(allowed)
  const first = allowed.find(table => table.dataSourceId === source.id)
  const postgres = source.engine === 'postgresql'
  const catalogSupported = source.engine === 'starrocks'
  const [catalog, setCatalog] = useState(first?.catalog ?? source.catalog ?? '')
  const [namespace, setNamespace] = useState(first ? (postgres ? first.schema ?? '' : first.database) : '')
  const [search, setSearch] = useState('')
  const catalogs = useQuery({
    queryKey: ['datasource-catalogs', source.slug],
    queryFn: () => api.dataSourceCatalogs(source.slug), enabled: catalogSupported, retry: false,
  })
  const namespaces = useQuery({
    queryKey: ['datasource-schemas', source.slug, catalog],
    queryFn: () => api.dataSourceSchemas(source.slug, catalog || undefined), retry: false,
  })
  const tables = useQuery({
    queryKey: ['datasource-tables', source.slug, catalog, namespace],
    queryFn: () => api.dataSourceTables(source.slug, { catalog: catalog || undefined, schema: namespace }),
    enabled: Boolean(namespace), retry: false,
  })
  const failedQuery = [catalogs, namespaces, tables].find(query => query.isError)
  const needle = search.trim().toLocaleLowerCase()
  const visibleTables = tables.data?.items.filter(table => table.name.toLocaleLowerCase().includes(needle)) ?? []
  const selected = draft.filter(table => table.dataSourceId === source.id)
  const browserOptions = (namespaces.data?.items ?? []).map(item => ({ value: item.name, label: item.name }))
  const catalogOptions = [...new Set([catalog, source.catalog, ...(catalogs.data?.items ?? [])])]
    .filter((name): name is string => Boolean(name)).map(name => ({ value: name, label: name }))
  const namespaceLabel = t(postgres ? 'datasets.schema' : 'datasets.shardDatabase')

  return <Drawer insideDialog open size="lg" title={t('datasets.shardConfigureSource')} description={`${logicalTable} · ${source.name}`}
    onClose={onClose} footer={<>
      <span className="field-hint">{t('datasets.shardTableCount', { count: selected.length })}</span>
      <div className="footer-actions">
        <Button type="button" variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="button" variant="primary" onClick={() => onApply(draft)}>{t('datasets.shardApplyTables')}</Button>
      </div>
    </>}>
    <div className="dataset-shard-picker">
      {postgres ? <div className="detail-row dataset-shard-picker__database">
        <span>{t('datasets.shardDatabase')}</span><strong>{source.database}</strong>
      </div> : null}
      {catalogSupported ? <Field label={t('datasource.catalog')} htmlFor={`${id}-catalog`}>
        <Combobox id={`${id}-catalog`} value={catalog} options={catalogOptions} placeholder={t('datasets.catalogDefault')}
          onChange={next => { setCatalog(next); setNamespace(''); setSearch('') }} />
      </Field> : null}
      <Field label={namespaceLabel} htmlFor={`${id}-namespace`}>
        <Combobox id={`${id}-namespace`} value={namespace} options={browserOptions} disabled={!namespaces.data}
          placeholder={namespaces.isLoading ? t('datasets.schemasLoading') : t('datasets.shardSelectNamespace')}
          onChange={next => { setNamespace(next); setSearch('') }} />
      </Field>
      {failedQuery ? <div className="dataset-shard-picker__status">
        <span className="field-error" role="alert">{errorText(failedQuery.error)}</span>
        <Button type="button" size="sm" onClick={() => void failedQuery.refetch()}>{t('common.retry')}</Button>
      </div> : null}
      {namespace && !failedQuery ? <section className="dataset-shard-picker__tables" aria-label={t('datasets.shardAvailableTables')}>
        {tables.isLoading ? <p className="field-hint" role="status">{t('datasets.tablesLoading')}</p> : null}
        {tables.data?.items.length ? <label className="dataset-shard-search">
          <SearchIcon size={15} />
          <Input aria-label={t('datasets.shardFilterTables')} placeholder={t('datasets.shardFilterTables')}
            value={search} onChange={event => setSearch(event.target.value)} />
        </label> : null}
        {!tables.isLoading && !visibleTables.length ? <p className="field-hint">{t(needle ? 'common.nothingMatches' : 'datasets.shardNoTables')}</p> : null}
        {visibleTables.length ? <ul>
          {visibleTables.map(({ name }) => {
            const target: DatasetShardTable = {
              dataSourceId: source.id, datasource: source.slug, catalog: catalog || undefined,
              database: postgres ? source.database : namespace, schema: postgres ? namespace : undefined, table: name,
            }
            const checked = draft.some(item => sameTable(item, target))
            return <li key={name}><label className="dataset-shard-pick-row">
              <input type="checkbox" checked={checked} onChange={event => {
                const selected = event.target.checked
                setDraft(previous => selected ? [...previous, target] : previous.filter(item => !sameTable(item, target)))
              }} />
              <span className="dataset-shard-pick-row__check" aria-hidden="true"><CheckIcon size={13} /></span>
              <span>{name}</span>
            </label></li>
          })}
        </ul> : null}
      </section> : null}
    </div>
  </Drawer>
}

function ShardRouteRules({ panelId, sharding, logicalTables, currentTable, setLogicalTable, allowed, sample, onSampleChange, errors, disabled, onChange }: {
  panelId: string
  sharding: DatasetDomainSharding
  logicalTables: string[]
  currentTable: string
  setLogicalTable: (table: string) => void
  allowed: DatasetShardTable[]
  sample: string
  onSampleChange: (sample: string) => void
  errors: Record<string, string>
  disabled: boolean
  onChange: (sharding: DatasetDomainSharding) => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const id = useId()
  const [checking, setChecking] = useState(false)
  const [preview, setPreview] = useState<{ route: DatasetShardRoute; sample: string; keySignature: string; target?: DatasetShardCoordinate; error?: string }>()
  const route = useMemo<DatasetShardRoute>(() => ({
    script: sharding.script ?? '', allowFanout: sharding.allowFanout, tables: allowed,
  }), [sharding.script, sharding.allowFanout, allowed])
  const keySignature = JSON.stringify([currentTable, sharding.keys])
  const shown = preview?.route === route && preview.sample === sample && preview.keySignature === keySignature ? preview : undefined

  const tryRoute = async () => {
    if (checking || disabled) return
    const draft = { route, sample, keySignature }
    try {
      const keys: unknown = JSON.parse(sample)
      if (!keys || typeof keys !== 'object' || Array.isArray(keys)) throw new Error()
    } catch {
      setPreview({ ...draft, error: t('datasets.shardSampleInvalid') })
      return
    }
    setChecking(true)
    setPreview(undefined)
    try {
      const target = await api.previewDatasetShardRoute({ route, table: currentTable, shardKeys: sharding.keys, keysJSON: sample })
      setPreview({ ...draft, target })
    } catch (err) {
      const problems = err instanceof ApiError ? fieldText(err) : {}
      setPreview({ ...draft, error: Object.values(problems)[0] || errorText(err) })
    } finally {
      setChecking(false)
    }
  }

  return <>
    <div role="tabpanel" hidden id={`${panelId}-panel-tables`} aria-labelledby={`${panelId}-tab-tables`} />
    <section className="dataset-shard-rules" role="tabpanel" id={`${panelId}-panel-routing`} aria-labelledby={`${panelId}-tab-routing`}>
      <Field label={t('datasets.shardScript')} htmlFor={`${id}-script`} error={errors['shardRoute.script']} help={t('datasets.shardScriptHelp')}>
        <CodeField id={`${id}-script`} label={t('datasets.shardScript')} language="plaintext" value={route.script}
          height="12rem" readOnly={disabled} onChange={script => onChange({ ...sharding, script })} />
      </Field>

      <div className="detail-row dataset-shard-rules__fanout">
        <div><strong>{t('datasets.shardFanout')}</strong><p className="field-hint">{t('datasets.shardFanoutHelp')}</p></div>
        <Toggle checked={Boolean(route.allowFanout)} label={t('datasets.shardFanout')} disabled={disabled}
          onChange={allowFanout => onChange({ ...sharding, allowFanout })} />
      </div>

      <section className="dataset-shard-test" aria-labelledby={`${id}-test`}>
        <div className="dataset-shard-heading"><h3 id={`${id}-test`}>{t('datasets.shardTest')}</h3></div>
        <Field label={t('datasets.shardLogicalTable')} htmlFor={`${id}-test-table`}>
          <Select id={`${id}-test-table`} value={currentTable} disabled={disabled || !logicalTables.length || checking}
            onChange={event => setLogicalTable(event.target.value)}>
            {!logicalTables.length ? <option value="">{t('datasets.shardSelectLogicalTable')}</option> : null}
            {logicalTables.map(name => <option value={name} key={name}>{name}</option>)}
          </Select>
        </Field>
        <Field label={t('datasets.shardSample')} htmlFor={`${id}-keys`} help={t('datasets.shardSampleHelp')} error={shown?.error}>
          <CodeField id={`${id}-keys`} label={t('datasets.shardSample')} language="json" height="5rem" value={sample}
            readOnly={disabled || checking} onChange={onSampleChange} />
        </Field>
        <div className="dataset-shard-test__actions">
          <Button type="button" size="sm" variant="secondary" loading={checking}
            disabled={disabled || !route.script.trim() || !sample.trim() || !sharding.keys.length || !route.tables.length}
            onClick={tryRoute}>{t('datasets.shardRunTest')}</Button>
          {shown?.target ? <div className="dataset-shard-test__result" role="status"><CheckIcon size={15} /><span>{addressOf(shown.target)}</span></div> : null}
        </div>
      </section>
    </section>
  </>
}

function namespaceOf(table: DatasetShardCoordinate) {
  return [table.catalog, table.database, table.schema].filter(Boolean).join(' / ')
}

function addressOf(table: DatasetShardCoordinate) {
  return [table.datasource, namespaceOf(table), table.table].join(' / ')
}

function sameTable(left: DatasetShardTable, right: DatasetShardTable) {
  return left.dataSourceId === right.dataSourceId && left.database === right.database && left.table === right.table &&
    (left.catalog || '') === (right.catalog || '') && (left.schema || '') === (right.schema || '')
}
