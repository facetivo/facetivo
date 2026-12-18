import { useRef, useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useLocation, useSearchParams } from 'react-router-dom'
import { Button, Field, Select, Spinner } from '@console/components/ui'
import { ChevronLeftIcon, SchemaIcon, SearchIcon } from '@console/components/icons'
import { SQLWorkbench } from '@console/components/sql/SQLWorkbench'
import { SQLText } from '@console/components/sql/SQLText'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { workbenchApi as api } from '@console/lib/api'
import type { DatasetShape } from '@console/types'
import { allFieldNodes, columnFromShape, datasetFieldNodes, definitionReference, fieldDisplayName, quoteFieldName as quote } from '@console/components/dataset/fields/fieldMetadata'
import { fieldTypeLabel } from '@console/components/dataset/fields/DatasetFieldTree'
import { DatasetSQLFields } from './DatasetSQLFields'
import { PanelSearch, useContainerWidth } from '../shell/Pane'
import type { DirectoryView } from './DatasetsPage'
import { useSpace } from '../../state/space'
import { nextPage, useDirectoryQuery, useLoaded } from '../../paging'

const UNRESOLVED_SCOPE = '__unresolved__'

function datasetStarter(dataset: DatasetShape | undefined) {
  if (!dataset) return { sql: '' }
  const fields = dataset.resultMode === 'aggregate' ? []
    : dataset.columns.filter((column) => column.show).slice(0, 6).map((column) => quote(column.name))
  const select = 'SELECT ' + (fields.length ? fields.join(', ') : 'COUNT(*) AS row_count')
  const relation = quote(dataset.slug)
  const from = select.length + '\nFROM '.length
  return {
    sql: `${select}\nFROM ${relation}`,
    insert: (text: string, reference?: boolean) => {
      if (reference) return { from, to: from + relation.length, text }
      const index = fields.indexOf(text)
      if (index < 0) return { from: select.length, to: select.length, text: ', ' + text }
      const start = 'SELECT '.length + fields.slice(0, index).reduce((offset, field) => offset + field.length + 2, 0)
      return { from: start, to: start + text.length, text }
    },
  }
}

export function DatasetSQLPage() {
  const space = useSpace()
  return <DatasetSQL key={space.homeKey} home={space.homeKey} directory={space.href('/datasets')} />
}

function DatasetSQL({ home, directory }: { home: string; directory: string }) {
  const { t, locale, errorText } = useI18n()
  const location = useLocation()
  const { ref, width } = useContainerWidth<HTMLElement>()
  const back = (location.state as { datasetReturn?: { id?: string; directory: DirectoryView } } | null)?.datasetReturn
  const [params, setParams] = useSearchParams()
  const scopeSelect = useRef<HTMLSelectElement>(null)
  const slug = params.get('dataset') ?? ''
  const requestedDomain = params.get('domainId')
  const [filter, setFilter] = useState('')
  const query = useDirectoryQuery(filter)
  const [selection, setSelected] = useState<string>()
  const domains = useQuery({ queryKey: ['dataset-domains', 'workbench', home],
    queryFn: () => api.listDatasetDomains(home), staleTime: 60_000 })
  const seed = useQuery({
    queryKey: ['dataset-sql-shape', home, slug],
    queryFn: () => api.datasetShape(slug, { group: home, expressions: true }),
    enabled: Boolean(slug),
    staleTime: 60_000,
  })
  const seedDataset = seed.data?.dataset
  const domainId = requestedDomain ?? seedDataset?.domainId ?? ''
  const resolved = requestedDomain !== null || !slug || Boolean(seedDataset)
  const selectedDomain = domains.data?.items.find((one) => one.id === domainId)
  const scopeAvailable = resolved && (!domainId || Boolean(selectedDomain))
  const missingDomain = Boolean(domainId && domains.data && !scopeAvailable)
  const scopeFailed = Boolean(domainId && !scopeAvailable && domains.isError)
  const seedUnavailable = Boolean(slug && requestedDomain === null && !seedDataset && seed.isError)
  const selected = selection ?? (scopeAvailable && (seedDataset?.domainId ?? '') === domainId ? seedDataset?.slug : undefined) ?? ''
  const catalog = useInfiniteQuery({
    queryKey: ['sql-datasets', home, domainId, query],
    queryFn: ({ pageParam }) => api.listDatasets({
      home, domainId, q: query, page: pageParam, pageSize: 40,
    }),
    enabled: scopeAvailable,
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const datasets = useLoaded(catalog.data).filter((one) => one.canQuery)
  const shape = useQuery({
    queryKey: ['dataset-sql-shape', home, selected],
    queryFn: () => api.datasetShape(selected, { group: home, expressions: true }),
    enabled: scopeAvailable && Boolean(selected),
    staleTime: 60_000,
  })
  const inspected = scopeAvailable && shape.data?.dataset && (shape.data.dataset.domainId ?? '') === domainId
    ? shape.data.dataset : undefined
  const completions = [
    ...datasets.map((one) => ({ label: one.slug, text: quote(one.slug), detail: one.name })),
    ...allFieldNodes(datasetFieldNodes((inspected?.columns ?? []).map(columnFromShape))).flatMap(node =>
      node.sql ? [{ label: node.path, text: node.sql, detail: fieldTypeLabel(node.column, t) }] : []),
    ...(inspected?.measures ?? []).map((one) => ({ label: one.name, text: quote(one.name) })),
    ...(inspected?.dataDefinitions ?? []).map((definition) => {
      const reference = definitionReference(definition)
      return { label: reference, text: reference, detail: fieldDisplayName(definition, inspected?.defaultLocale ?? locale, locale) }
    }),
    ...(inspected ? shape.data?.sqlFunctions ?? [] : []).map((one) => ({ label: one.name, text: `${one.name}(`, detail: one.signature })),
    ...(inspected ? shape.data?.sqlFeatures ?? [] : []).map((one) => ({ label: one.name, text: one.name, detail: one.signature })),
  ]
  const analysis = (location.state as { analysis?: { home: string; slug: string; sql: string } } | null)?.analysis
  const starter = analysis && analysis.home === home && analysis.slug === inspected?.slug && typeof analysis.sql === 'string'
    ? { sql: analysis.sql } : datasetStarter(inspected)
  const chooseDomain = (id: string) => {
    setSelected(undefined)
    setParams((old) => {
      const next = new URLSearchParams(old)
      next.set('domainId', id)
      return next
    }, { replace: true, state: location.state })
  }
  if (slug && requestedDomain === null && seed.isPending) return <div className="wb-main"><Spinner /></div>

  const unlistedDomain = domainId && !scopeAvailable
  const scopeValue = resolved ? domainId : UNRESOLVED_SCOPE
  const scopeNotice = missingDomain || seedUnavailable || scopeFailed
    ? <div className="sql-workbench-scope-notice" role="status">
      <span>{t(scopeFailed ? 'sql.scopeLoadError' : seedUnavailable ? 'sql.scopeDatasetUnavailable' : 'sql.scopeUnavailableHint')}</span>
      {scopeFailed ? <Button size="sm" onClick={() => void domains.refetch()}>{t('common.retry')}</Button> :
        <Button size="sm" onClick={() => { chooseDomain(''); scopeSelect.current?.focus() }}>{t('sql.scopeUseStandalone')}</Button>}
    </div> : null

  return <main ref={ref} className="wb-main sql-workbench-page">
    <SQLWorkbench title={t('sql.datasetTitle')} scopeKey={`workbench:${home}`} compact={width <= 900} runID={params.get('run') ?? ''}
      openRun={(run) => setParams((old) => { const next = new URLSearchParams(old); next.set('run', run); return next }, { state: location.state })}
      backLink={<Link to={back?.id ? `${directory}/${encodeURIComponent(back.id)}` : directory}
        state={back ? { datasetDirectory: back.directory } : undefined}
        className="icon-btn" aria-label={t('sql.backToDatasets')} title={t('sql.backToDatasets')}><ChevronLeftIcon size={16} /></Link>}
      target={<Field label={t('sql.scope')} hint={selectedDomain?.kind === 'sharded' ? t('datasets.shardDomainQueryHint') : undefined}>
        <Select ref={scopeSelect} value={scopeValue} aria-invalid={missingDomain || seedUnavailable || undefined}
        onChange={(event) => { press('sql.scope'); chooseDomain(event.target.value) }}>
          <option value="">{t('datasets.standaloneDatasets')}</option>
          {!resolved || unlistedDomain ? <option value={scopeValue} disabled>
            {t(missingDomain || seedUnavailable || scopeFailed ? 'sql.scopeUnavailable' : 'sql.scopeLoading')}
          </option> : null}
          {domains.data?.items.length ? <optgroup label={t('datasets.domain')}>
            {domains.data.items.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}
          </optgroup> : null}
      </Select></Field>}
      dialect="dataset" domainId={domainId || undefined} initialSQL={starter.sql} canRun={scopeAvailable} scopeNotice={scopeNotice}
      scopeName={(id) => id ? domains.data?.items.find((domain) => domain.id === id)?.name
        ?? t(domains.isPending ? 'sql.scopeLoading' : 'sql.scopeUnavailable') : t('datasets.standaloneDatasets')}
      onLoadRun={(run) => {
        press('sql.history')
        if ((run.domainId ?? '') !== domainId || !resolved) chooseDomain(run.domainId ?? '')
      }}
      completions={completions}
      api={{
        submit: (input) => { press('sql.run'); return api.submitSQLRun({ ...input, groupId: home }) },
        list: (cursor) => api.listSQLRuns({ groupId: home, cursor }),
        run: api.sqlRun, result: api.sqlResult,
        cancel: (run) => { press('sql.cancel'); return api.cancelSQLRun(run) },
      }}
      catalog={(insert) => <>
        <h2>{t('sql.catalog')}</h2>
        {scopeAvailable ? <>
          <PanelSearch label={t('datasets.searchLabel')} placeholder={t('datasets.searchPlaceholder')} value={filter}
            onChange={setFilter} icon={<SearchIcon size={15} />} />
          {catalog.isPending ? <p className="field-hint" role="status">{t('workbench.resourcesWait')}</p> : null}
          {catalog.isError ? <div role="alert">
            <p className="field-error">{errorText(catalog.error)}</p>
            <Button size="sm" loading={catalog.isFetching} onClick={() => {
              if (catalog.isFetchNextPageError) void catalog.fetchNextPage()
              else void catalog.refetch()
            }}>{t('common.retry')}</Button>
          </div> : null}
          {catalog.isSuccess && !catalog.hasNextPage && !datasets.length ? <p className="muted">{t('sql.noDatasetsInScope')}</p> : null}
          <ul className="sql-workbench-object-list">{datasets.map((one) => <li key={one.id}>
            <button type="button" className="sql-catalog-dataset" aria-pressed={selected === one.slug} onClick={() => setSelected(one.slug)}>
              <SchemaIcon size={14} />
              <span><SQLText>{one.name}</SQLText>{one.slug !== one.name ? <small><SQLText>{one.slug}</SQLText></small> : null}</span>
            </button>
          </li>)}</ul>
          {catalog.hasNextPage && !catalog.isError ? <Button size="sm" loading={catalog.isFetchingNextPage} onClick={() => void catalog.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
          {shape.isError ? <div role="alert">
            <p className="field-error">{errorText(shape.error)}</p>
            <Button size="sm" loading={shape.isFetching} onClick={() => void shape.refetch()}>{t('common.retry')}</Button>
          </div> : shape.isFetching ? <p className="field-hint" role="status">{t('workbench.resourcesWait')}</p> : null}
          {inspected && selected ? <DatasetSQLFields key={selected} dataset={inspected}
            insertName={(name, literal, reference) => {
              press('sql.insert')
              const text = literal ? name : quote(name)
              insert(text, starter.insert?.(text, reference))
            }} /> : null}
        </> : !scopeNotice ? <Spinner /> : null}
      </>} />
  </main>
}
