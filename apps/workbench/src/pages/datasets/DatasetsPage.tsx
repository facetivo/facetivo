import { useEffect, useId, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, EmptyState, IconButton, Spinner, Tabs } from '@console/components/ui'
import type { WorkbenchDataset, DatasetMeasure } from '@console/types'
import { ChevronLeftIcon, ChevronRightIcon, CloseIcon, PanelLeftIcon, RefreshIcon, SchemaIcon, SearchIcon } from '@console/components/icons'
import { SQLWorkspaceLink } from '@console/components/sql/SQLWorkspaceLink'
import LoadMore from '../../components/LoadMore'
import { useDirectoryQuery, nextPage } from '../../paging'
import { PageHead, PanelResize, PanelSearch, useContainerWidth, usePaneNavigationFocus, usePanelResize, usePaneOpen } from '../shell/Pane'
import { DirectoryToolbar } from '../../components/ResourceDirectory'
import { useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { DatasetDomainPicker } from '@console/components/dataset/domains/DatasetDomainPicker'
import { datasetFieldNodes, measureMatches, fieldDisplayName, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import { DatasetFieldReference, FieldPathCopy } from '@console/components/dataset/fields/DatasetFieldReference'
import { DatasetFieldDrawer, DatasetFieldEmpty, DatasetFieldEntry, DatasetFieldTree } from '@console/components/dataset/fields/DatasetFieldTree'
import { DatasetDefinitions } from './DatasetDefinitions'
import { DatasetAnalysis } from './DatasetAnalysis'
import { defaultChoice, type AnalysisChoice } from './analysis'
import { isFormulaField } from '@console/components/dataset/fields/aggregations'
import { acceptsCatalogColumn, FieldCatalogKindMenu, type FieldCatalogKind } from '@console/components/dataset/fields/FieldCatalogFilter'
import './datasets-content.css'

const PAGE_SIZE = 20

export type DirectoryView = {
  search: string
  domainId?: string
  detailSearch?: string
  listSelected?: boolean
  returnFocus?: boolean
  analysis?: { home: string; id: string; choice: AnalysisChoice }
}

export function DatasetsPage() {
  const { t, errorText } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()
  const location = useLocation()
  const id = workspaceRouteID(useParams().id)
  const home = space.homeKey
  const view: DirectoryView = (location.state as { datasetDirectory?: DirectoryView } | null)?.datasetDirectory ?? { search: '' }
  const detailSearch = view.detailSearch ?? ''
  const directoryTerm = useDirectoryQuery(view.search)
  const siblingTerm = useDirectoryQuery(detailSearch)
  const filter = id ? detailSearch : view.search
  const query = id ? siblingTerm : directoryTerm
  const domainId = view.domainId
  const navigateDirectory = (next: DirectoryView, selected = id, replace = true) => {
    const path = selected ? `/datasets/${encodeURIComponent(selected)}` : '/datasets'
    navigate(space.href(path), { replace, state: { datasetDirectory: next } })
  }
  const searchRef = useRef<HTMLInputElement>(null)
  const { ref: rootRef, width } = useContainerWidth<HTMLElement>()
  const inspectorRef = useRef<HTMLElement>(null)
  const directoryRef = useRef<HTMLElement>(null)
  const sqlRef = useRef<HTMLAnchorElement>(null)
  const restoreRef = useRef<string | null>(null)
  const directoryId = useId()
  const [open, setOpen] = usePaneOpen('datasets', true)
  const listSelected = Boolean(view.listSelected)
  const compact = width < 820
  const directoryVisible = !id || (compact ? listSelected : open)
  const resize = usePanelResize({ storageKey: 'wb.pane.width:/datasets', availableWidth: width, initialWidth: 320, minWidth: 260, maxWidth: 520, contentMinWidth: 540 })
  usePaneNavigationFocus(location.pathname, listSelected, compact && Boolean(id), listSelected ? directoryRef : inspectorRef)
  useEffect(() => {
    if (!id && restoreRef.current && rootRef.current) {
      const target = [...rootRef.current.querySelectorAll<HTMLAnchorElement>('[data-dataset-id]')].find((one) => one.dataset.datasetId === restoreRef.current)
      ;(target ?? searchRef.current)?.focus({ preventScroll: true })
      restoreRef.current = null
    }
  }, [id, rootRef])

  useEffect(() => {
    if (view.returnFocus) sqlRef.current?.focus({ preventScroll: true })
  }, [view.returnFocus])

  const setFilter = (search: string) => navigateDirectory(id
    ? { ...view, detailSearch: search, returnFocus: false }
    : { ...view, search, returnFocus: false })
  const detailQuery = useQuery({
    queryKey: ['dataset', 'catalog', id, home],
    queryFn: () => api.dataset(id!, { group: home }),
    enabled: Boolean(id),
  })
  const detail = detailQuery.data?.dataset
  const catalogReady = !id || Boolean(detail)
  const catalogDomain = id ? detail?.domainId ?? '' : domainId
  const domainsQuery = useQuery({
    queryKey: ['dataset-domains', 'workbench', home],
    queryFn: () => api.listDatasetDomains(home),
    staleTime: 60_000,
    enabled: !id,
  })
  const listQuery = useInfiniteQuery({
    queryKey: ['datasets', 'catalog', 'workbench', home, catalogDomain, query],
    queryFn: ({ pageParam }) => api.listDatasetCatalog({ home, q: query, domainId: catalogDomain, page: pageParam, pageSize: PAGE_SIZE }),
    enabled: catalogReady,
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const sections = catalogReady ? listQuery.data?.pages.flatMap((page) => page.sections) ?? [] : []
  const loaded = sections.flatMap((section) => section.items)
  const showGroupNames = catalogDomain === undefined && (Boolean(domainsQuery.data?.items.length) || sections.some((section) => section.domainId))
  const selectedDomain = domainsQuery.data?.items.find((item) => item.id === domainId)
  const domainName = detail?.domainId ? detail.domainName || t('datasets.domain') : t('datasets.standalone')
  const siblingScope = detail?.domainId ? domainName : t('datasets.standaloneDatasets')
  const inspectorVisible = Boolean(id) && (!compact || !listSelected)
  const heading = inspectorVisible ? detail?.name || t('datasets.detailTitle') : t('nav.datasets')
  const splitHeader = inspectorVisible && directoryVisible && !compact
  const setDomainId = (nextDomain: string | undefined) => navigateDirectory({ search: view.search, domainId: nextDomain }, '')
  const close = () => { restoreRef.current = id ?? null; navigateDirectory({ search: view.search, domainId }, '', false) }
  const select = (selected: string) => navigateDirectory({ ...view, listSelected: false, returnFocus: false }, selected, selected === id)
  const toggleDirectory = () => {
    if (compact) {
      navigateDirectory({ ...view, listSelected: !listSelected, returnFocus: false })
    } else setOpen(!open)
  }
  const toggleLabel = compact ? t(listSelected ? 'workbench.layout.backToContent' : 'workbench.layout.backToList', { name: t('nav.datasets') }) : t(open ? 'workbench.layout.hideList' : 'workbench.layout.showList', { name: t('nav.datasets') })
  const activeIndex = loaded.findIndex((one) => one.id === id)
  const refreshFailed = listQuery.isError || (!id && domainsQuery.isError) || detailQuery.isError
  const refreshCatalog = () => {
    if (listQuery.isFetchNextPageError) void listQuery.fetchNextPage()
    else void listQuery.refetch()
  }
  const refresh = () => {
    if (catalogReady) refreshCatalog()
    if (!id) void domainsQuery.refetch()
    if (id) void detailQuery.refetch()
  }
  // Replace only the entry we are about to leave. Browser Back can then
  // restore the analysis without a history entry (or query) for each edit.
  const rememberAnalysis = (choice: AnalysisChoice) => navigate(location, {
    replace: true, preventScrollReset: true,
    state: { ...location.state, datasetDirectory: { ...view, returnFocus: false, analysis: { home, id, choice } } },
  })
  const sqlDataset = inspectorVisible && detail?.canQuery ? detail : undefined
  const sqlParams = new URLSearchParams()
  if (sqlDataset) sqlParams.set('dataset', sqlDataset.slug)
  if (catalogReady && catalogDomain) sqlParams.set('domainId', catalogDomain)
  const sqlPath = space.href('/datasets/sql') + (sqlParams.size ? `?${sqlParams}` : '')
  const sqlReturn = { id, directory: { ...view, returnFocus: true } }
  const openSql = async (sql: string, choice: AnalysisChoice) => {
    if (!sqlDataset) return
    await rememberAnalysis(choice)
    navigate(sqlPath, { state: {
      analysis: { home, slug: sqlDataset.slug, sql },
      datasetReturn: { id, directory: { ...sqlReturn.directory, analysis: { home, id: sqlDataset.id, choice } } },
    } })
  }
  const rows = (list: WorkbenchDataset[]) => <div className="wb-dataset-entries">
    {list.map((dataset) => <Link className={`wb-row wb-directory-entry wb-dataset-entry${id === dataset.id ? ' wb-row-on' : ''}`} key={dataset.id} data-dataset-id={dataset.id} data-active={id === dataset.id || undefined}
      aria-label={dataset.name} aria-describedby={dataset.description ? `dataset-summary-${dataset.id}` : undefined}
      aria-current={id === dataset.id ? 'page' : undefined} to={space.href(`/datasets/${encodeURIComponent(dataset.id)}`)}
      replace={id === dataset.id} state={{ datasetDirectory: { ...view, listSelected: false, returnFocus: false } }}>
      <SchemaIcon size={15} />
      <span className="dataset-row-identity">
        <span className="wb-row-name dataset-row-name" title={dataset.name}>{dataset.name}</span>
        {dataset.description ? <span className="wb-dataset-row-summary" id={`dataset-summary-${dataset.id}`}>{dataset.description}</span> : null}
      </span>
      <ChevronRightIcon className="wb-dataset-entry-arrow" size={13} />
    </Link>)}
  </div>

  const paneSwitch = id ? <button type="button" className="wb-pane-switch" aria-label={toggleLabel} title={toggleLabel} aria-expanded={compact ? undefined : directoryVisible} aria-controls={directoryId} onClick={toggleDirectory}>
    {compact ? (listSelected ? <ChevronRightIcon size={17} /> : <ChevronLeftIcon size={17} />) : <PanelLeftIcon size={17} />}
  </button> : null

  return <main ref={rootRef} className="wb-main wb-datasets-workspace" data-resizing={resize.resizing || undefined} data-compact={compact || undefined}
    data-directory-index={!id || undefined} data-list-view={compact && listSelected || undefined}
    style={{ '--pane-width': `${resize.width}px` } as CSSProperties}>
    <PageHead variant={inspectorVisible ? undefined : 'page'}
      toggle={paneSwitch}
      directoryControls={splitHeader ? <>{paneSwitch}<span>{t('nav.datasets')}</span></> : undefined} action={<>
      {!compact && inspectorVisible ? <div className="wb-dataset-inspector-actions" role="group" aria-label={t('datasets.content.directory')}>
        {loaded.length > 1 && activeIndex >= 0 ? <>
          <IconButton label={t('datasets.content.previous')} disabled={activeIndex === 0} onClick={() => select(loaded[activeIndex - 1].id)}><ChevronLeftIcon size={15} /></IconButton>
          <IconButton label={t('datasets.content.next')} disabled={activeIndex >= loaded.length - 1} onClick={() => select(loaded[activeIndex + 1].id)}><ChevronRightIcon size={15} /></IconButton>
        </> : null}
        <IconButton label={t('common.close')} title={t('datasets.catalogAll')} onClick={close}><CloseIcon size={16} /></IconButton>
      </div> : null}
      {!compact || refreshFailed ? <IconButton label={t(refreshFailed ? 'common.retry' : 'common.refresh')} onClick={refresh}
        disabled={listQuery.isFetching || domainsQuery.isFetching || detailQuery.isFetching}><RefreshIcon size={15} /></IconButton> : null}
      <SQLWorkspaceLink ref={sqlRef} to={sqlPath} state={{ datasetReturn: sqlReturn }} label={t('sql.open')} />
    </>}>
      <h1 className={inspectorVisible ? 'wb-resource-title' : 'wb-page-title'} title={heading}>{heading}</h1>
    </PageHead>
    <div className="wb-datasets-body" data-inspecting={Boolean(id) || undefined}>
      <section id={directoryId} ref={directoryRef} tabIndex={-1} className="wb-dataset-directory" aria-label={t('datasets.content.directory')} hidden={!directoryVisible} inert={!directoryVisible}>
        {id ? <div className="wb-dataset-sibling-head">
          {detail ? <h2 title={siblingScope}>{siblingScope}</h2> : null}
          <Link to={space.href('/datasets')} onClick={(event) => {
            if (event.button === 0 && !event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey) restoreRef.current = id
          }}>{t('datasets.catalogAll')}</Link>
        </div> : null}
        {catalogReady ? <>
          <DirectoryToolbar inputRef={searchRef} value={filter} onChange={setFilter}
            label={t('datasets.searchLabel')} placeholder={t('datasets.searchPlaceholder')} />
          <div className="wb-dataset-domain-body">
            {!id ? <DatasetDomainPicker catalog={domainsQuery.data} loading={domainsQuery.isFetching} selected={domainId} onSelect={setDomainId} /> : null}
            <div className="wb-dataset-directory-scroll">
              {!id && domainsQuery.isError ? <div className="wb-dataset-notice" role="alert">
                <p className="field-error">{errorText(domainsQuery.error)}</p>
                <Button size="sm" loading={domainsQuery.isFetching} onClick={() => void domainsQuery.refetch()}>{t('common.retry')}</Button>
              </div> : null}
              {!id && selectedDomain?.description ? <p className="wb-dataset-domain-description">{selectedDomain.description}</p> : null}
              {listQuery.isPending ? <div className="panel-loading" role="status"><Spinner /></div> : listQuery.isError && !loaded.length ? <div className="wb-dataset-notice" role="alert">
                <EmptyState title={t('datasets.catalogLoadError')} description={errorText(listQuery.error)}
                  action={<Button size="sm" loading={listQuery.isFetching} onClick={refreshCatalog}>{t('common.retry')}</Button>} />
              </div> : !loaded.length ? <div className="wb-dataset-notice"><EmptyState title={t(query || catalogDomain !== undefined ? 'datasets.emptyFiltered' : 'datasets.workbenchEmptyTitle')}
                description={t(query || catalogDomain !== undefined ? 'datasets.emptyFilteredHint' : 'datasets.workbenchEmptyDescription')} />{query || (!id && domainId !== undefined) ? <Button onClick={() => {
                  if (id) setFilter('')
                  else navigateDirectory({ search: '' }, '')
                }}>{t('common.clearFilters')}</Button> : null}</div> : <>
                {sections.map((section, index) => <section key={section.items[0].id} className="wb-dataset-directory-group">
                  {showGroupNames && sections[index - 1]?.domainId !== section.domainId
                    ? <h2 title={section.domainName}>{section.domainId ? section.domainName : t('datasets.standaloneDatasets')}</h2> : null}
                  {rows(section.items)}
                </section>)}
                {listQuery.isError ? <div className="wb-dataset-notice" role="alert">
                  <p className="field-error">{errorText(listQuery.error)}</p>
                  <Button size="sm" loading={listQuery.isFetching} onClick={refreshCatalog}>{t('common.retry')}</Button>
                </div> : listQuery.hasNextPage ? <>
                  <LoadMore fetching={listQuery.isFetchingNextPage} onReach={() => void listQuery.fetchNextPage()} /><Button className="wb-dataset-load" size="sm" disabled={listQuery.isFetchingNextPage} onClick={() => void listQuery.fetchNextPage()}>{t('common.loadMore')}</Button>
                </> : null}
              </>}
            </div>
          </div>
        </> : detailQuery.isPending ? <div className="panel-loading" role="status"><Spinner /></div> : null}
      </section>
      {id && directoryVisible && !compact ? <PanelResize resize={resize} label={t('workbench.layout.resizePanel', { name: t('datasets.content.directory') })} /> : null}
      {id ? <section ref={inspectorRef} tabIndex={-1} className="wb-dataset-inspector wb-content-frame" aria-label={t('datasets.detailTitle')} hidden={!inspectorVisible} inert={!inspectorVisible}>
        {detailQuery.isPending ? <div className="panel-loading" role="status"><Spinner /></div> : <>
          {detailQuery.isError ? <div className="wb-dataset-notice" role="alert">
            <EmptyState title={t('datasets.detailLoadError')} description={errorText(detailQuery.error)}
              action={<Button size="sm" loading={detailQuery.isFetching} onClick={() => void detailQuery.refetch()}>{t('common.retry')}</Button>} />
          </div> : null}
          {detail ? <DatasetInspector key={`${home}:${detail.id}`} dataset={detail} domainName={domainName} openSql={openSql}
            openDashboard={async (path, choice) => {
              await rememberAnalysis(choice)
              navigate(space.href(path))
            }}
            initial={view.analysis?.home === home && view.analysis.id === detail.id ? view.analysis.choice : undefined} /> : null}
        </>}
      </section> : null}
    </div>
  </main>
}

function DatasetInspector({ dataset, domainName, openSql, openDashboard, initial }: {
  dataset: WorkbenchDataset
  domainName: string
  openSql: (sql: string, choice: AnalysisChoice) => void
  openDashboard: (path: string, choice: AnalysisChoice) => void
  initial?: AnalysisChoice
}) {
  const { t, locale } = useI18n()
  const space = useSpace()
  const tabsId = useId()
  const [choice, setChoice] = useState(initial ?? defaultChoice)
  const [selectedPane, setPane] = useState<'columns' | 'measures' | 'about' | 'definitions' | 'analysis'>(initial ? 'analysis' : 'columns')
  const pane = (selectedPane === 'definitions' || selectedPane === 'analysis') && !dataset.canQuery ? 'columns' : selectedPane
  const [filter, setFilter] = useState('')
  const [kind, setKind] = useState<FieldCatalogKind>('all')
  const [selection, setSelection] = useState<{ node?: DatasetFieldNode; measure?: DatasetMeasure }>()
  const analyze = (changes: Partial<AnalysisChoice>) => {
    press('dataset.analyzeField')
    // Opening an existing measure from the catalog keeps its aggregation and sort position.
    if (!changes.metric || ![choice, ...choice.additional ?? []].some((one) => one.metric === changes.metric)) {
      setChoice({ ...choice, ...changes, ...(changes.filters
        ? { filters: [...new Set([...(choice.filters ?? []), ...changes.filters])] } : {}) })
    }
    setSelection(undefined)
    setPane('analysis')
    requestAnimationFrame(() => document.getElementById(`${tabsId}-tab-analysis`)?.focus())
  }
  const field = selection?.node && isFormulaField(selection.node) ? selection.node : undefined
  const groupable = dataset.canQuery && field?.column.dimension && (dataset.kind !== 'table' || dataset.resultMode === 'aggregate')
  const metric = selection?.measure ? `measure:${selection.measure.name}`
    : field?.column.aggregatable && dataset.kind !== 'table' ? `field:${field.path}` : undefined
  const nodes = datasetFieldNodes(dataset.columns)
  const term = filter.trim().toLocaleLowerCase(locale)
  const measures = dataset.measures.filter((item) => measureMatches(item, term, locale))
  const bound = (value: number | null | undefined) => value ? `${value} s` : t('datasets.defaultBound')
  const panes: { value: typeof pane; label: string }[] = [
    { value: 'columns', label: t('datasets.tabColumns') },
    { value: 'measures', label: t('datasets.tabMeasures') },
    ...(dataset.canQuery ? [{ value: 'definitions' as const, label: t('datasets.dataDefinitions') }] : []),
    ...(dataset.canQuery ? [{ value: 'analysis' as const, label: t('datasets.analyze') }] : []),
    { value: 'about', label: t('datasets.domainAbout') },
  ]

  return <>
    <Tabs id={tabsId} value={pane} onChange={(next) => {
      if (next !== pane) press(`dataset.${next}`)
      setPane(next)
      setFilter('')
      setKind('all')
      setSelection(undefined)
    }} label={t('datasets.tabs')} items={panes} />
    {panes.filter((item) => item.value !== pane).map((item) => <div key={item.value} hidden role="tabpanel"
      id={`${tabsId}-panel-${item.value}`} aria-labelledby={`${tabsId}-tab-${item.value}`} />)}
    <div className="wb-dataset-tab-panel" role="tabpanel" id={`${tabsId}-panel-${pane}`}
      aria-labelledby={`${tabsId}-tab-${pane}`} tabIndex={pane === 'about' ? 0 : undefined}>
      {pane === 'columns' || pane === 'measures' ? <div className="wb-dataset-field-toolbar">
        <PanelSearch value={filter} onChange={setFilter} placeholder={t('datasets.content.searchFields')} icon={<SearchIcon size={15} />} />
        {pane === 'columns' ? <FieldCatalogKindMenu columnsOnly kind={kind} onKind={setKind} /> : null}
      </div> : null}
      {pane === 'analysis' ? <div className="wb-dataset-inspector-scroll">
        <DatasetAnalysis slug={dataset.slug} home={space.homeKey} onSql={(sql) => openSql(sql, choice)}
          onDashboard={(path) => openDashboard(path, choice)} choice={choice} onChange={setChoice} />
      </div> : pane === 'definitions' ? <DatasetDefinitions home={space.homeKey} source={dataset} canEdit={space.canEdit} onAnalyze={analyze} />
        : <div className="wb-dataset-inspector-scroll">
        {pane === 'about' ? <div className="wb-dataset-about">
          {dataset.description ? <p>{dataset.description}</p> : null}
          {!dataset.domainId ? <p>{t('datasets.standaloneHint')}</p> : null}
          <dl><dt>{t('datasets.content.reference')}</dt><dd className="wb-dataset-about-reference"><code>{dataset.slug}</code>
            <DatasetFieldReference value={dataset.slug} label={t('datasets.content.copyReference')} />
          </dd><dt>{t('datasets.domain')}</dt><dd>{domainName}</dd><dt>{t('datasets.kind')}</dt><dd>{t(`datasets.kind${dataset.kind === 'table' ? 'Table' : dataset.kind === 'virtual' ? 'Virtual' : 'Physical'}`)}</dd><dt>{t('datasets.tabAccess')}</dt><dd>{t(dataset.restricted ? 'datasets.content.restricted' : 'datasets.content.unrestricted')}</dd>
            <dt>{t('datasets.resultMode')}</dt><dd>{t(dataset.resultMode === 'aggregate' ? 'datasets.aggregateOnly' : 'datasets.allowDetail')}</dd>
          </dl>
          <details><summary>{t('datasets.content.queryLimits')}</summary><dl><dt>{t('datasets.queryTimeout')}</dt><dd>{bound(dataset.queryTimeoutSeconds)}</dd><dt>{t('datasets.answerTtl')}</dt><dd>{bound(dataset.answerTtlSeconds)}</dd><dt>{t('datasets.refresh')}</dt><dd>{bound(dataset.refreshSeconds)}</dd></dl></details>
        </div> : pane === 'columns' ? <DatasetFieldTree nodes={nodes} defaultLocale={dataset.defaultLocale} search={filter}
          accept={(node) => acceptsCatalogColumn(node, kind)} filterKey={kind === 'all' ? '' : kind}
          onSelect={node => { press('dataset.field'); setSelection({ node }) }} actions={node => <FieldPathCopy node={node} />} />
          : measures.length ? <ul className="dataset-field-tree">{measures.map(measure => {
            const label = fieldDisplayName(measure, dataset.defaultLocale, locale)
            return <DatasetFieldEntry key={measure.name} name={label} title={label === measure.name ? label : `${label} · ${measure.name}`}
              type={t('datasets.fieldMeasure')} onSelect={() => { press('dataset.field'); setSelection({ measure }) }}>
              <DatasetFieldReference value={measure.name} label={t('datasets.content.copyField', { name: measure.name })} />
            </DatasetFieldEntry>
          })}</ul> : <DatasetFieldEmpty>{t(term ? 'common.nothingMatches' : 'datasets.content.noMeasures')}</DatasetFieldEmpty>}
      </div>}
    </div>
    {selection ? <DatasetFieldDrawer {...selection} defaultLocale={dataset.defaultLocale} onClose={() => setSelection(undefined)}
      footer={dataset.canQuery && (groupable || metric || field?.column.filterable) ? <>
        {field?.column.filterable ? <Button size="sm" onClick={() => analyze({
          conditions: [...(choice.conditions ?? []), { field: field.path, op: 'eq', value: '' }],
        })}>{t('datasets.analysisByFilter')}</Button> : null}
        {groupable ? <Button size="sm" onClick={() => analyze({ dimension: field.path, grain: '', order: undefined, weekStart: undefined })}>{t('datasets.groupByField')}</Button> : null}
        {metric ? <Button size="sm" variant="primary" onClick={() => analyze({ metric, fn: '' })}>{t('datasets.useMetric')}</Button> : null}
      </> : undefined} /> : null}
  </>
}
