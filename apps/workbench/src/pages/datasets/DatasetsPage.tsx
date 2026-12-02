import { Fragment, useEffect, useId, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useLocation, useNavigate, useParams } from 'react-router-dom'
import { workbenchApi as api } from '@console/lib/api'
import { localizedText } from '@console/lib/text'
import { useI18n } from '@console/i18n'
import { Button, EmptyState, IconButton, Spinner, Tabs } from '@console/components/ui'
import type { WorkbenchDataset, DatasetColumn, DatasetMeasure } from '@console/types'
import { CheckIcon, ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon, CloseIcon, CopyIcon, PanelLeftIcon, RefreshIcon, SchemaIcon, SearchIcon } from '@console/components/icons'
import LoadMore from '../../components/LoadMore'
import { copyText } from '../../clipboard'
import { nextPage } from '../../paging'
import { PageHead, PanelResize, useContainerWidth, usePanelResize, usePaneOpen } from '../shell/Pane'
import { useSpace } from '../../state/space'
import { DatasetDomainPicker, matchesDatasetDomain } from '@console/components/dataset/DatasetDomainPicker'
import { fieldPath, fieldType } from '@console/components/dataset/fieldMetadata'
import { DatasetDefinitions } from './DatasetDefinitions'
import './datasets-content.css'

const PAGE_SIZE = 20

export type DirectoryView = { search: string; domainId?: string; listSelected?: boolean; returnFocus?: boolean }

export function DatasetsPage() {
  const { t, errorText } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()
  const location = useLocation()
  const { id } = useParams<{ id?: string }>()
  const home = space.homeKey
  const view = (location.state as { datasetDirectory?: DirectoryView } | null)?.datasetDirectory
  const filter = view?.search ?? ''
  const [query, setQuery] = useState(() => filter.trim())
  const domainId = view?.domainId
  const navigateDirectory = (next: DirectoryView, selected = id, replace = true) => {
    const path = selected ? `/datasets/${encodeURIComponent(selected)}` : '/datasets'
    navigate(space.href(path), { replace, state: { datasetDirectory: next } })
  }
  const searchRef = useRef<HTMLInputElement>(null)
  const { ref: rootRef, width } = useContainerWidth<HTMLElement>()
  const inspectorRef = useRef<HTMLElement>(null)
  const directoryRef = useRef<HTMLElement>(null)
  const sqlRef = useRef<HTMLButtonElement>(null)
  const restoreRef = useRef<string | null>(null)
  const directoryId = useId()
  const [open, setOpen] = usePaneOpen('datasets', true)
  const listSelected = Boolean(view?.listSelected)
  const compact = width < 820
  const directoryVisible = !id || (compact ? listSelected : open)
  const resize = usePanelResize({ storageKey: 'wb.pane.width:/datasets', availableWidth: width, initialWidth: 320, minWidth: 260, maxWidth: 520, contentMinWidth: 540 })
  useEffect(() => {
    if (id && compact) {
      if (listSelected) directoryRef.current?.focus({ preventScroll: true })
      else inspectorRef.current?.focus({ preventScroll: true })
    }
    if (!id && restoreRef.current && rootRef.current) {
      const target = [...rootRef.current.querySelectorAll<HTMLButtonElement>('[data-dataset-id]')].find((one) => one.dataset.datasetId === restoreRef.current)
      ;(target ?? searchRef.current)?.focus({ preventScroll: true })
      restoreRef.current = null
    }
  }, [id, compact, listSelected, rootRef])

  useEffect(() => {
    if (view?.returnFocus) sqlRef.current?.focus({ preventScroll: true })
  }, [view?.returnFocus])

  const setFilter = (search: string) => navigateDirectory({ search, domainId, listSelected })

  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(filter.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [filter])

  const domainsQuery = useQuery({
    queryKey: ['dataset-domains', 'workbench', home],
    queryFn: () => api.listDatasetDomains(home),
    staleTime: 60_000,
  })
  const listQuery = useInfiniteQuery({
    queryKey: ['datasets', 'catalog', 'workbench', home, domainId, query],
    queryFn: ({ pageParam }) => api.listDatasetCatalog({ home, q: query, domainId, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const sections = listQuery.data?.pages.flatMap((page) => page.sections) ?? []
  const loaded = sections.flatMap((section) => section.items)
  const total = listQuery.data?.pages.at(-1)?.total ?? 0
  const selectedDomain = domainsQuery.data?.items.find((item) => item.id === domainId)
  const detailQuery = useQuery({
    queryKey: ['dataset', 'catalog', id, home],
    queryFn: () => api.dataset(id!, { group: home }),
    enabled: Boolean(id),
  })
  const selectedDataset = detailQuery.data?.dataset
  const detail = selectedDataset && matchesDatasetDomain(selectedDataset, domainId) ? selectedDataset : undefined
  const inspectorVisible = Boolean(id) && (!compact || !listSelected) && (!selectedDataset || Boolean(detail))
  const setDomainId = (nextDomain: string | undefined) => {
    const selected = selectedDataset ?? loaded.find((dataset) => dataset.id === id)
    const keepSelection = nextDomain === undefined || (selected && matchesDatasetDomain(selected, nextDomain))
    navigateDirectory({ search: filter, domainId: nextDomain, listSelected }, keepSelection ? id : '')
  }
  const close = () => { restoreRef.current = id ?? null; navigateDirectory({ search: filter, domainId }, '', false) }
  const select = (selected: string) => navigateDirectory({ search: filter, domainId }, selected, selected === id)
  const toggleDirectory = () => {
    if (compact) {
      navigateDirectory({ search: filter, domainId, listSelected: !listSelected })
    } else setOpen(!open)
  }
  const toggleLabel = compact ? t(listSelected ? 'workbench.layout.backToContent' : 'workbench.layout.backToList', { name: t('nav.datasets') }) : t(open ? 'workbench.layout.hideList' : 'workbench.layout.showList', { name: t('nav.datasets') })
  const activeIndex = loaded.findIndex((one) => one.id === id)
  const refresh = () => {
    if (listQuery.isFetchNextPageError) void listQuery.fetchNextPage()
    else void listQuery.refetch()
    void domainsQuery.refetch()
    if (id) void detailQuery.refetch()
  }
  const openSql = () => {
    const dataset = inspectorVisible && detail?.canQuery ? detail : null
    const params = new URLSearchParams()
    const queryDomain = dataset ? dataset.domainId : domainId
    if (dataset) params.set('dataset', dataset.slug)
    if (queryDomain) params.set('domainId', queryDomain)
    const path = space.href('/datasets/sql')
    navigate(params.size ? `${path}?${params}` : path, { state: {
      datasetReturn: {
        id,
        directory: { search: filter, domainId, listSelected, returnFocus: true },
      },
    } })
  }
  const rows = (list: WorkbenchDataset[]) => <div className="wb-dataset-entries">
    {list.map((dataset) => <button type="button" className="wb-dataset-entry" key={dataset.id} data-dataset-id={dataset.id} data-active={id === dataset.id || undefined}
      aria-current={id === dataset.id ? 'true' : undefined} onClick={() => select(dataset.id)}>
      <SchemaIcon size={15} />
      <span className="dataset-row-identity">
        <span className="dataset-row-name" title={dataset.name}>{dataset.name}</span>
        {dataset.slug !== dataset.name ? <code className="dataset-row-slug" title={dataset.slug}>{dataset.slug}</code> : null}
      </span>
      <span className="wb-dataset-entry-count" title={t('datasets.columns')}>{dataset.columnCount}</span>
      <span className="wb-dataset-entry-count" title={t('datasets.measures')}>{dataset.measureCount}</span>
      <ChevronRightIcon className="wb-dataset-entry-arrow" size={13} />
    </button>)}
  </div>

  return <main ref={rootRef} className="wb-main wb-datasets-workspace" data-resizing={resize.resizing || undefined} data-compact={compact || undefined}
    style={{ '--dataset-directory-width': `${resize.width}px` } as CSSProperties}>
    <PageHead toggle={id ? <button type="button" className="wb-pane-switch" aria-label={toggleLabel} title={toggleLabel} aria-expanded={directoryVisible} aria-controls={directoryId} onClick={toggleDirectory}><PanelLeftIcon size={17} /></button> : undefined} action={<>
      <Button ref={sqlRef} size="sm" onClick={openSql}>{t('sql.open')}</Button>
      <IconButton label={t('common.retry')} onClick={refresh} disabled={listQuery.isFetching || domainsQuery.isFetching || detailQuery.isFetching}><RefreshIcon size={15} /></IconButton>
    </>}>
      <h1 className="wb-page-title">{t('nav.datasets')}</h1>
      <span className="wb-dataset-total" aria-live="polite">{listQuery.isPending ? '—' : total}</span>
    </PageHead>
    <div className="wb-datasets-body" data-inspecting={Boolean(id) || undefined}>
      <section id={directoryId} ref={directoryRef} tabIndex={-1} className="wb-dataset-directory" aria-label={t('datasets.content.directory')} hidden={!directoryVisible} inert={!directoryVisible}>
        <div className="wb-dataset-toolbar">
          <div className="wb-dataset-search"><SearchIcon size={15} /><input ref={searchRef} value={filter} aria-label={t('datasets.searchLabel')} placeholder={t('datasets.searchPlaceholder')}
            onChange={(event) => setFilter(event.target.value)} onKeyDown={(event) => { if (event.key === 'Escape' && filter) { setFilter(''); event.stopPropagation() } }} />
            {filter ? <button type="button" aria-label={t('common.clear')} onClick={() => { setFilter(''); searchRef.current?.focus() }}><CloseIcon size={12} /></button> : null}
          </div>
        </div>
        <div className="wb-dataset-domain-body">
          <DatasetDomainPicker catalog={domainsQuery.data} selected={domainId} onSelect={setDomainId} />
          <div className="wb-dataset-directory-scroll">
            {domainsQuery.isError ? <p className="wb-dataset-notice field-error" role="alert">{errorText(domainsQuery.error)}</p> : null}
            {selectedDomain?.description ? <p className="wb-dataset-domain-description">{selectedDomain.description}</p> : null}
            <div className="wb-dataset-columns" aria-hidden="true"><span /> <span>{t('datasets.content.name')}</span><span>{t('datasets.columns')}</span><span>{t('datasets.measures')}</span><span /></div>
            {listQuery.isPending ? <div className="panel-loading"><Spinner /></div> : listQuery.isError && !loaded.length ? <div className="wb-dataset-notice" role="alert">
              <EmptyState title={t('datasets.catalogLoadError')} description={errorText(listQuery.error)} />
            </div> : !loaded.length ? <div className="wb-dataset-notice"><EmptyState title={t(query || domainId !== undefined ? 'datasets.emptyFiltered' : 'datasets.workbenchEmptyTitle')}
              description={t(query || domainId !== undefined ? 'datasets.emptyFilteredHint' : 'datasets.workbenchEmptyDescription')} />{query || domainId !== undefined ? <Button onClick={() => {
                navigateDirectory({ search: '', listSelected })
              }}>{t('common.clearFilters')}</Button> : null}</div> : <>
              {sections.map((section, index) => <section key={section.items[0].id} className="wb-dataset-directory-group">
                {domainId === undefined && sections[index - 1]?.domainId !== section.domainId
                  ? <h2 title={section.domainName}>{section.domainId ? section.domainName : t('datasets.standaloneDatasets')}</h2> : null}
                {rows(section.items)}
              </section>)}
              {listQuery.isError ? <p className="wb-dataset-notice field-error" role="alert">{errorText(listQuery.error)}</p> : listQuery.hasNextPage ? <>
                <LoadMore fetching={listQuery.isFetchingNextPage} onReach={() => void listQuery.fetchNextPage()} /><Button className="wb-dataset-load" size="sm" disabled={listQuery.isFetchingNextPage} onClick={() => void listQuery.fetchNextPage()}>{t('common.loadMore')}</Button>
              </> : null}
            </>}
          </div>
        </div>
        <footer className="wb-dataset-directory-footer">{t('datasets.content.loaded', { count: loaded.length, total })}</footer>
      </section>
      {id && directoryVisible && !compact ? <PanelResize resize={resize} label={t('workbench.layout.resizePanel', { name: t('datasets.content.directory') })} /> : null}
      {id ? <section ref={inspectorRef} tabIndex={-1} className="wb-dataset-inspector" aria-label={t('datasets.detailTitle')} hidden={!inspectorVisible} inert={!inspectorVisible}>
        <header className="wb-dataset-inspector-head"><div><span>{t('datasets.detailTitle')}</span><h2>{detail?.name || '—'}</h2></div>
          <div className="wb-dataset-inspector-actions">
            <IconButton label={t('datasets.content.previous')} disabled={activeIndex <= 0} onClick={() => select(loaded[activeIndex - 1].id)}><ChevronLeftIcon size={15} /></IconButton>
            <IconButton label={t('datasets.content.next')} disabled={activeIndex < 0 || activeIndex >= loaded.length - 1} onClick={() => select(loaded[activeIndex + 1].id)}><ChevronRightIcon size={15} /></IconButton>
            <IconButton label={t('common.close')} onClick={close}><CloseIcon size={16} /></IconButton>
          </div>
        </header>
        {detailQuery.isPending ? <div className="panel-loading"><Spinner /></div> : detailQuery.isError ? <div className="wb-dataset-notice" role="alert"><EmptyState title={t('datasets.detailLoadError')} description={errorText(detailQuery.error)} /></div> : detail ? <DatasetInspector key={`${home}:${detail.id}`} dataset={detail} /> : null}
      </section> : null}
    </div>
  </main>
}

function CopyValue({ value, label }: { value: string; label: string }) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  const mounted = useRef(true)
  const timer = useRef(0)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; window.clearTimeout(timer.current) } }, [])
  return <button className="wb-dataset-copy" type="button" aria-label={copied ? t('shared.copied') : label} title={label} onClick={async () => {
    if (!await copyText(value) || !mounted.current) return
    setCopied(true)
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setCopied(false), 1500)
  }}>{copied ? <CheckIcon size={13} /> : <CopyIcon size={13} />}</button>
}

function isColumn(value: DatasetColumn | DatasetMeasure): value is DatasetColumn {
  return 'dataType' in value
}

function DatasetInspector({ dataset }: { dataset: WorkbenchDataset }) {
  const { t, locale } = useI18n()
  const space = useSpace()
  const domainName = dataset.domainId ? dataset.domainName || dataset.domainId : t('datasets.standalone')
  const [selectedPane, setPane] = useState<'columns' | 'measures' | 'about' | 'definitions'>('columns')
  const pane = selectedPane === 'definitions' && !dataset.canQuery ? 'columns' : selectedPane
  const [filter, setFilter] = useState('')
  const [expanded, setExpanded] = useState<string | null>(null)
  const [field, setField] = useState<{ column: DatasetColumn; path: string } | null>(null)
  const searchRef = useRef<HTMLInputElement>(null)
  const fieldLabel = (one: DatasetColumn | DatasetMeasure) => localizedText(one.labels, dataset.defaultLocale, locale) || one.name
  const count = pane === 'columns' ? dataset.columnCount : dataset.measureCount
  const term = filter.trim().toLocaleLowerCase(locale)
  const matches = (one: DatasetColumn | DatasetMeasure, extra: string) =>
    [one.name, fieldLabel(one), localizedText(one.description, dataset.defaultLocale, locale), extra]
      .some((value) => value.toLocaleLowerCase(locale).includes(term))
  const columns = dataset.columns.filter((one) => matches(one, one.dataType))
  const measures = dataset.measures.filter((one) => matches(one, one.expression))
  const fieldRoot = columns.find((column) => column.name === expanded)
  const flags = (one: DatasetColumn) => [one.dimension ? t('datasets.dimension') : '', one.filterable ? t('datasets.filterable') : '', one.aggregatable ? t('datasets.aggregatable') : '', one.temporal ? t('datasets.temporal') : ''].filter(Boolean)
  const bound = (value: number | null | undefined) => value ? `${value} s` : t('datasets.defaultBound')
  function columnDetails(column: DatasetColumn, path: string, referenceLabel: 'datasets.sqlFieldName' | 'datasets.schemaPath') {
    const label = localizedText(column.labels, dataset.defaultLocale, locale)
    const description = localizedText(column.description, dataset.defaultLocale, locale)
    const usage = flags(column)
    const format = column.format
    return <>
      <dl>
        <dt>{t(referenceLabel)}</dt><dd><code>{path}</code></dd>
        {label && label !== column.name ? <><dt>{t('datasets.displayName')}</dt><dd>{label}</dd></> : null}
        {column.nativeType && column.nativeType !== fieldType(column) ? <>
          <dt>{t('datasets.nativeType')}</dt><dd><code>{column.nativeType}</code></dd>
        </> : null}
        {column.temporal && format?.kind === 'layout' && typeof format.layout === 'string' && format.layout ? <>
          <dt>{t('datasets.timeLayout')}</dt><dd><code>{format.layout}</code></dd>
        </> : null}
        {column.temporal && format?.kind === 'epoch' && typeof format.unit === 'string' && format.unit ? <>
          <dt>{t('datasets.timeEpochUnit')}</dt><dd>{format.unit}</dd>
        </> : null}
        {column.dataType === 'datetime' && typeof format?.tz === 'string' && format.tz ? <>
          <dt>{t('datasets.timeZone')}</dt><dd>{format.tz}</dd>
        </> : null}
      </dl>
      {description ? <p>{description}</p> : null}
      {usage.length ? <p>{usage.join(' · ')}</p> : null}
      {column.allowMapKeys ? <p>{t('datasets.allowMapKeysLabel')}</p> : null}
      {column.expression ? <pre>{column.expression}</pre> : null}
      {column.tags?.length ? <p className="wb-dataset-tags">{column.tags.join(' · ')}</p> : null}
    </>
  }

  function fieldTree(column: DatasetColumn, path: string) {
    const children = (column.fields ?? []).map((child) => ({ column: child, name: child.name, path: fieldPath(path, child.name) }))
    if (column.element) children.push({ column: column.element, name: t('datasets.schemaElement'), path: `${path}[]` })
    if (column.value) children.push({ column: column.value, name: t('datasets.schemaValue'), path: `${path}{value}` })
    if (!children.length) return null
    return <ul className="wb-dataset-nested-fields">
      {children.map((child) => {
        const branch = fieldTree(child.column, child.path)
        return <li key={child.path}>
          {branch ? <details><summary title={child.name} onClick={() => setField({ column: child.column, path: child.path })}>
            {child.name}
          </summary>{branch}</details> : <button type="button" aria-pressed={field?.path === child.path} title={child.name}
            onClick={() => setField({ column: child.column, path: child.path })}>{child.name}</button>}
        </li>
      })}
    </ul>
  }

  const detailOf = (one: DatasetColumn | DatasetMeasure, label: string) => <div className="wb-dataset-field-detail">
    {isColumn(one) ? columnDetails(one, fieldPath('', one.name), 'datasets.sqlFieldName') : <>
      {label !== one.name ? <p><strong>{label}</strong></p> : null}
      <dl><dt>{t('datasets.measureName')}</dt><dd><code>{one.name}</code></dd></dl>
      {localizedText(one.description, dataset.defaultLocale, locale) ? <p>{localizedText(one.description, dataset.defaultLocale, locale)}</p> : null}
      {one.expression ? <pre>{one.expression}</pre> : null}
      {one.tags?.length ? <p className="wb-dataset-tags">{one.tags.join(' · ')}</p> : null}
    </>}
  </div>

  return <>
    <div className="wb-dataset-identity"><code>{dataset.slug}</code><CopyValue value={dataset.slug} label={t('datasets.content.copyReference')} />
      <span>{domainName}</span></div>
    <Tabs value={pane} onChange={(next) => { setPane(next); setFilter(''); setExpanded(null); setField(null) }} label={t('datasets.tabs')} items={[
      { value: 'columns', label: `${t('datasets.tabColumns')} ${dataset.columnCount}` },
      { value: 'measures', label: `${t('datasets.tabMeasures')} ${dataset.measureCount}` },
      ...(dataset.canQuery ? [{ value: 'definitions' as const, label: t('datasets.dataDefinitions') }] : []),
      { value: 'about', label: t('datasets.domainAbout') },
    ]} />
    {pane === 'columns' || pane === 'measures' ? <div className="wb-dataset-field-toolbar"><div className="wb-dataset-search"><SearchIcon size={13} />
      <input ref={searchRef} value={filter} aria-label={t('datasets.content.searchFields')} placeholder={t('datasets.content.searchFields')} onChange={(event) => setFilter(event.target.value)}
        onKeyDown={(event) => { if (event.key === 'Escape' && filter) { setFilter(''); event.stopPropagation() } }} />
      {filter ? <button type="button" aria-label={t('common.clear')} onClick={() => { setFilter(''); searchRef.current?.focus() }}><CloseIcon size={12} /></button> : null}
    </div><span>{(pane === 'columns' ? columns.length : measures.length)} / {count}</span></div> : null}
    <div className="wb-dataset-inspector-scroll">
      {pane === 'definitions' ? <DatasetDefinitions home={space.homeKey} dataset={dataset.id} canEdit={space.canEdit} />
        : pane === 'about' ? <div className="wb-dataset-about">
        {dataset.description ? <p>{dataset.description}</p> : null}
        {!dataset.domainId ? <p>{t('datasets.standaloneHint')}</p> : null}
        <dl><dt>{t('datasets.domain')}</dt><dd>{domainName}</dd><dt>{t('datasets.kind')}</dt><dd>{t(`datasets.kind${dataset.kind === 'table' ? 'Table' : dataset.kind === 'virtual' ? 'Virtual' : 'Physical'}`)}</dd><dt>{t('datasets.tabAccess')}</dt><dd>{t(dataset.restricted ? 'datasets.content.restricted' : 'datasets.content.unrestricted')}</dd>
          <dt>{t('datasets.resultMode')}</dt><dd>{t(dataset.resultMode === 'aggregate' ? 'datasets.aggregateOnly' : 'datasets.allowDetail')}</dd>
        </dl>
        <details><summary>{t('datasets.content.queryLimits')}</summary><dl><dt>{t('datasets.queryTimeout')}</dt><dd>{bound(dataset.queryTimeoutSeconds)}</dd><dt>{t('datasets.answerTtl')}</dt><dd>{bound(dataset.answerTtlSeconds)}</dd><dt>{t('datasets.refresh')}</dt><dd>{bound(dataset.refreshSeconds)}</dd></dl></details>
      </div> : (pane === 'columns' ? columns : measures).length ? <table className="wb-dataset-fields-table">
        <thead><tr><th>{t(pane === 'columns' ? 'datasets.columnName' : 'datasets.measureName')}</th><th>{t(pane === 'columns' ? 'datasets.columnType' : 'datasets.measureExpression')}</th><th><span className="wb-visually-hidden">{t('common.actions')}</span></th></tr></thead>
        <tbody>{(pane === 'columns' ? columns : measures).map((one) => {
          const label = fieldLabel(one)
          return <Fragment key={one.name}>
            <tr data-expanded={expanded === one.name || undefined}>
              <td><button className="wb-dataset-field-name" type="button" aria-expanded={expanded === one.name}
                onClick={() => { setExpanded(expanded === one.name ? null : one.name); setField(null) }}><ChevronDownIcon size={11} /><span title={label}>{label}</span></button></td>
              <td><code title={isColumn(one) ? fieldType(one) : one.expression}>{isColumn(one) ? fieldType(one) : one.expression}</code></td>
              <td><CopyValue value={one.name} label={t('datasets.content.copyField', { name: one.name })} /></td>
            </tr>
            {pane === 'measures' && expanded === one.name ? <tr><td colSpan={3}>{detailOf(one, label)}</td></tr> : null}
          </Fragment>
        })}</tbody>
      </table> : <div className="wb-dataset-notice"><p>{t(filter ? 'common.nothingMatches' : pane === 'columns' ? 'datasets.content.noColumns' : 'datasets.content.noMeasures')}</p></div>}
    </div>
    {pane === 'columns' && fieldRoot ? <section className="wb-dataset-column-properties" aria-label={t('datasets.columnProperties')}>
      {fieldTree(fieldRoot, fieldPath('', fieldRoot.name))}
      {field ? <div className="wb-dataset-field-detail">{columnDetails(field.column, field.path, 'datasets.schemaPath')}</div>
        : detailOf(fieldRoot, fieldLabel(fieldRoot))}
    </section> : null}
  </>
}
