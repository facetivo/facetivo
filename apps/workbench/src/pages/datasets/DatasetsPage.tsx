import { useEffect, useId, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, EmptyState, IconButton, Spinner, Tabs } from '@console/components/ui'
import type { WorkbenchDataset, DatasetMeasure } from '@console/types'
import { ChevronLeftIcon, ChevronRightIcon, CloseIcon, PanelLeftIcon, RefreshIcon, SchemaIcon, SearchIcon } from '@console/components/icons'
import LoadMore from '../../components/LoadMore'
import { useDirectoryQuery, nextPage } from '../../paging'
import { PageHead, PanelResize, PanelSearch, useContainerWidth, usePaneNavigationFocus, usePanelResize, usePaneOpen } from '../shell/Pane'
import { DirectoryToolbar } from '../../components/ResourceDirectory'
import { useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { DatasetDomainPicker } from '@console/components/dataset/domains/DatasetDomainPicker'
import { allFieldNodes, datasetFieldNodes, fieldDescription, fieldDisplayName, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import { DatasetFieldReference, FieldPathCopy } from '@console/components/dataset/fields/DatasetFieldReference'
import { DatasetFieldDrawer, DatasetFieldEmpty, DatasetFieldEntry, DatasetFieldTree, fieldNodeMatches } from '@console/components/dataset/fields/DatasetFieldTree'
import { DatasetDefinitions } from './DatasetDefinitions'
import './datasets-content.css'

const PAGE_SIZE = 20

export type DirectoryView = { search: string; domainId?: string; detailSearch?: string; listSelected?: boolean; returnFocus?: boolean }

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
  const sqlRef = useRef<HTMLButtonElement>(null)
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
      const target = [...rootRef.current.querySelectorAll<HTMLButtonElement>('[data-dataset-id]')].find((one) => one.dataset.datasetId === restoreRef.current)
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
  const total = listQuery.data?.pages.at(-1)?.total ?? 0
  const selectedDomain = domainsQuery.data?.items.find((item) => item.id === domainId)
  const domainName = detail?.domainId ? detail.domainName || detail.domainId : t('datasets.standalone')
  const siblingScope = detail?.domainId ? domainName : t('datasets.standaloneDatasets')
  const inspectorVisible = Boolean(id) && (!compact || !listSelected)
  const heading = inspectorVisible ? detail?.name || t('datasets.detailTitle') : t('nav.datasets')
  const splitHeader = inspectorVisible && directoryVisible && !compact && width - resize.width >= 640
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
  const refresh = () => {
    if (catalogReady) {
      if (listQuery.isFetchNextPageError) void listQuery.fetchNextPage()
      else void listQuery.refetch()
    }
    if (!id) void domainsQuery.refetch()
    if (id) void detailQuery.refetch()
  }
  const openSql = () => {
    const dataset = inspectorVisible && detail?.canQuery ? detail : null
    const params = new URLSearchParams()
    const queryDomain = catalogReady ? catalogDomain : undefined
    if (dataset) params.set('dataset', dataset.slug)
    if (queryDomain) params.set('domainId', queryDomain)
    const path = space.href('/datasets/sql')
    navigate(params.size ? `${path}?${params}` : path, { state: {
      datasetReturn: {
        id,
        directory: { ...view, returnFocus: true },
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

  const paneSwitch = id ? <button type="button" className="wb-pane-switch" aria-label={toggleLabel} title={toggleLabel} aria-expanded={compact ? undefined : directoryVisible} aria-controls={directoryId} onClick={toggleDirectory}>
    {compact ? (listSelected ? <ChevronRightIcon size={17} /> : <ChevronLeftIcon size={17} />) : <PanelLeftIcon size={17} />}
  </button> : null

  return <main ref={rootRef} className="wb-main wb-datasets-workspace" data-resizing={resize.resizing || undefined} data-compact={compact || undefined}
    data-directory-index={!id || undefined} data-list-view={compact && listSelected || undefined}
    style={{ '--pane-width': `${resize.width}px` } as CSSProperties}>
    <PageHead variant={inspectorVisible ? undefined : 'page'}
      toggle={paneSwitch}
      directoryControls={splitHeader ? <>{paneSwitch}<span>{t('nav.datasets')}</span></> : undefined} action={<>
      <Button ref={sqlRef} size="sm" onClick={openSql}>{t('sql.open')}</Button>
      <IconButton label={t('common.retry')} onClick={refresh} disabled={listQuery.isFetching || domainsQuery.isFetching || detailQuery.isFetching}><RefreshIcon size={15} /></IconButton>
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
            {!id ? <DatasetDomainPicker catalog={domainsQuery.data} selected={domainId} onSelect={setDomainId} /> : null}
            <div className="wb-dataset-directory-scroll">
              {!id && domainsQuery.isError ? <p className="wb-dataset-notice field-error" role="alert">{errorText(domainsQuery.error)}</p> : null}
              {!id && selectedDomain?.description ? <p className="wb-dataset-domain-description">{selectedDomain.description}</p> : null}
              <div className="wb-dataset-columns" aria-hidden="true"><span />
                <span>{t('datasets.content.name')}{listQuery.isSuccess ? <span className="wb-dataset-total"> · {total}</span> : null}</span>
                <span>{t('datasets.columns')}</span><span>{t('datasets.measures')}</span><span /></div>
              {listQuery.isPending ? <div className="panel-loading"><Spinner /></div> : listQuery.isError && !loaded.length ? <div className="wb-dataset-notice" role="alert">
                <EmptyState title={t('datasets.catalogLoadError')} description={errorText(listQuery.error)} />
              </div> : !loaded.length ? <div className="wb-dataset-notice"><EmptyState title={t(query || catalogDomain !== undefined ? 'datasets.emptyFiltered' : 'datasets.workbenchEmptyTitle')}
                description={t(query || catalogDomain !== undefined ? 'datasets.emptyFilteredHint' : 'datasets.workbenchEmptyDescription')} />{query || (!id && domainId !== undefined) ? <Button onClick={() => {
                  if (id) setFilter('')
                  else navigateDirectory({ search: '' }, '')
                }}>{t('common.clearFilters')}</Button> : null}</div> : <>
                {sections.map((section, index) => <section key={section.items[0].id} className="wb-dataset-directory-group">
                  {catalogDomain === undefined && sections[index - 1]?.domainId !== section.domainId
                    ? <h2 title={section.domainName}>{section.domainId ? section.domainName : t('datasets.standaloneDatasets')}</h2> : null}
                  {rows(section.items)}
                </section>)}
                {listQuery.isError ? <p className="wb-dataset-notice field-error" role="alert">{errorText(listQuery.error)}</p> : listQuery.hasNextPage ? <>
                  <LoadMore fetching={listQuery.isFetchingNextPage} onReach={() => void listQuery.fetchNextPage()} /><Button className="wb-dataset-load" size="sm" disabled={listQuery.isFetchingNextPage} onClick={() => void listQuery.fetchNextPage()}>{t('common.loadMore')}</Button>
                </> : null}
              </>}
            </div>
          </div>
          <footer className="wb-dataset-directory-footer" aria-live="polite">{t('datasets.content.loaded', { count: loaded.length, total })}</footer>
        </> : detailQuery.isPending ? <div className="panel-loading"><Spinner /></div> : null}
      </section>
      {id && directoryVisible && !compact ? <PanelResize resize={resize} label={t('workbench.layout.resizePanel', { name: t('datasets.content.directory') })} /> : null}
      {id ? <section ref={inspectorRef} tabIndex={-1} className="wb-dataset-inspector" aria-label={t('datasets.detailTitle')} hidden={!inspectorVisible} inert={!inspectorVisible}>
        <header className="wb-dataset-inspector-head">
          {detail ? <div className="wb-dataset-identity"><code title={detail.slug}>{detail.slug}</code>
            <DatasetFieldReference value={detail.slug} label={t('datasets.content.copyReference')} />
            <span title={domainName}>{domainName}</span>
          </div> : null}
          <div className="wb-dataset-inspector-actions">
            <IconButton label={t('datasets.content.previous')} disabled={activeIndex <= 0} onClick={() => select(loaded[activeIndex - 1].id)}><ChevronLeftIcon size={15} /></IconButton>
            <IconButton label={t('datasets.content.next')} disabled={activeIndex < 0 || activeIndex >= loaded.length - 1} onClick={() => select(loaded[activeIndex + 1].id)}><ChevronRightIcon size={15} /></IconButton>
            <IconButton label={t('common.close')} onClick={close}><CloseIcon size={16} /></IconButton>
          </div>
        </header>
        {detailQuery.isPending ? <div className="panel-loading"><Spinner /></div> : detailQuery.isError ? <div className="wb-dataset-notice" role="alert"><EmptyState title={t('datasets.detailLoadError')} description={errorText(detailQuery.error)} /></div> : detail ? <DatasetInspector key={`${home}:${detail.id}`} dataset={detail} domainName={domainName} /> : null}
      </section> : null}
    </div>
  </main>
}

function DatasetInspector({ dataset, domainName }: { dataset: WorkbenchDataset; domainName: string }) {
  const { t, locale } = useI18n()
  const space = useSpace()
  const [selectedPane, setPane] = useState<'columns' | 'measures' | 'about' | 'definitions'>('columns')
  const pane = selectedPane === 'definitions' && !dataset.canQuery ? 'columns' : selectedPane
  const [filter, setFilter] = useState('')
  const [selection, setSelection] = useState<{ node?: DatasetFieldNode; measure?: DatasetMeasure }>()
  const nodes = datasetFieldNodes(dataset.columns)
  const count = pane === 'columns' ? dataset.columnCount : dataset.measureCount
  const term = filter.trim().toLocaleLowerCase(locale)
  const matches = (measure: DatasetMeasure) =>
    [measure.name, fieldDisplayName(measure, dataset.defaultLocale, locale), fieldDescription(measure.description, dataset.defaultLocale, locale), measure.expression]
      .some(value => value.toLocaleLowerCase(locale).includes(term))
  const measures = dataset.measures.filter(matches)
  const columnCount = nodes.filter(node => allFieldNodes([node]).some(child => fieldNodeMatches(child, filter, dataset.defaultLocale, locale, t))).length
  const bound = (value: number | null | undefined) => value ? `${value} s` : t('datasets.defaultBound')

  return <>
    <Tabs value={pane} onChange={(next) => { setPane(next); setFilter(''); setSelection(undefined) }} label={t('datasets.tabs')} items={[
      { value: 'columns', label: `${t('datasets.tabColumns')} ${dataset.columnCount}` },
      { value: 'measures', label: `${t('datasets.tabMeasures')} ${dataset.measureCount}` },
      ...(dataset.canQuery ? [{ value: 'definitions' as const, label: t('datasets.dataDefinitions') }] : []),
      { value: 'about', label: t('datasets.domainAbout') },
    ]} />
    {pane === 'columns' || pane === 'measures' ? <div className="wb-dataset-field-toolbar">
      <PanelSearch value={filter} onChange={setFilter} placeholder={t('datasets.content.searchFields')} icon={<SearchIcon size={15} />} />
      <span>{(pane === 'columns' ? columnCount : measures.length)} / {count}</span></div> : null}
    {pane === 'definitions' ? <DatasetDefinitions home={space.homeKey} dataset={dataset.id} defaultLocale={dataset.defaultLocale} canEdit={space.canEdit} />
      : <div className="wb-dataset-inspector-scroll">
      {pane === 'about' ? <div className="wb-dataset-about">
        {dataset.description ? <p>{dataset.description}</p> : null}
        {!dataset.domainId ? <p>{t('datasets.standaloneHint')}</p> : null}
        <dl><dt>{t('datasets.domain')}</dt><dd>{domainName}</dd><dt>{t('datasets.kind')}</dt><dd>{t(`datasets.kind${dataset.kind === 'table' ? 'Table' : dataset.kind === 'virtual' ? 'Virtual' : 'Physical'}`)}</dd><dt>{t('datasets.tabAccess')}</dt><dd>{t(dataset.restricted ? 'datasets.content.restricted' : 'datasets.content.unrestricted')}</dd>
          <dt>{t('datasets.resultMode')}</dt><dd>{t(dataset.resultMode === 'aggregate' ? 'datasets.aggregateOnly' : 'datasets.allowDetail')}</dd>
        </dl>
        <details><summary>{t('datasets.content.queryLimits')}</summary><dl><dt>{t('datasets.queryTimeout')}</dt><dd>{bound(dataset.queryTimeoutSeconds)}</dd><dt>{t('datasets.answerTtl')}</dt><dd>{bound(dataset.answerTtlSeconds)}</dd><dt>{t('datasets.refresh')}</dt><dd>{bound(dataset.refreshSeconds)}</dd></dl></details>
      </div> : pane === 'columns' ? <DatasetFieldTree nodes={nodes} defaultLocale={dataset.defaultLocale} search={filter}
        onSelect={node => setSelection({ node })} actions={node => <FieldPathCopy node={node} />} />
        : measures.length ? <ul className="dataset-field-tree">{measures.map(measure => {
          const label = fieldDisplayName(measure, dataset.defaultLocale, locale)
          return <DatasetFieldEntry key={measure.name} name={label} title={label === measure.name ? label : `${label} · ${measure.name}`}
            type={t('datasets.fieldMeasure')} onSelect={() => setSelection({ measure })}>
            <DatasetFieldReference value={measure.name} label={t('datasets.content.copyField', { name: measure.name })} />
          </DatasetFieldEntry>
        })}</ul> : <DatasetFieldEmpty>{t(term ? 'common.nothingMatches' : 'datasets.content.noMeasures')}</DatasetFieldEmpty>}
    </div>}
    {selection ? <DatasetFieldDrawer {...selection} defaultLocale={dataset.defaultLocale} onClose={() => setSelection(undefined)} /> : null}
  </>
}
