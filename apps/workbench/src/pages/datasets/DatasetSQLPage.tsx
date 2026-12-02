import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useLocation, useSearchParams } from 'react-router-dom'
import { Button, Field, Input, Select, Spinner } from '@console/components/ui'
import { ChevronLeftIcon } from '@console/components/icons'
import { matchesDatasetDomain } from '@console/components/dataset/domains/DatasetDomainPicker'
import { SQLWorkbench } from '@console/components/sql/SQLWorkbench'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { allFieldNodes, columnFromShape, datasetFieldNodes, quoteFieldName as quote } from '@console/components/dataset/fields/fieldMetadata'
import { fieldTypeLabel } from '@console/components/dataset/fields/DatasetFieldTree'
import { DatasetSQLFields } from './DatasetSQLFields'
import type { DirectoryView } from './DatasetsPage'
import { useSpace } from '../../state/space'
import { nextPage, useLoaded } from '../../paging'

export function DatasetSQLPage() {
  const space = useSpace()
  return <DatasetSQL key={space.homeKey} home={space.homeKey} directory={space.href('/datasets')} />
}

function DatasetSQL({ home, directory }: { home: string; directory: string }) {
  const { t, errorText } = useI18n()
  const location = useLocation()
  const back = (location.state as { datasetReturn?: { id?: string; directory: DirectoryView } } | null)?.datasetReturn
  const [params, setParams] = useSearchParams()
  const slug = params.get('dataset') ?? ''
  const requestedDomain = params.get('domainId')
  const [filter, setFilter] = useState('')
  const [selection, setSelected] = useState<string>()
  const domains = useQuery({ queryKey: ['dataset-domains', 'workbench', home],
    queryFn: () => api.listDatasetDomains(home), staleTime: 60_000 })
  const seed = useQuery({
    queryKey: ['dataset-sql-shape', home, slug],
    queryFn: () => api.datasetShape(slug, { group: home, expressions: true }),
    enabled: Boolean(slug),
    staleTime: 60_000,
  })
  const domainId = requestedDomain ?? seed.data?.dataset.domainId ?? ''
  const starter = seed.data?.dataset && matchesDatasetDomain(seed.data.dataset, domainId) ? seed.data.dataset : undefined
  const selected = selection ?? starter?.slug ?? ''
  const catalog = useInfiniteQuery({
    queryKey: ['sql-datasets', home, domainId, filter],
    queryFn: ({ pageParam }) => api.listDatasets({
      home, domainId, q: filter, page: pageParam, pageSize: 40,
    }),
    enabled: !slug || requestedDomain !== null || !seed.isPending,
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const datasets = useLoaded(catalog.data).filter((one) => one.canQuery)
  const shape = useQuery({
    queryKey: ['dataset-sql-shape', home, selected],
    queryFn: () => api.datasetShape(selected, { group: home, expressions: true }),
    enabled: Boolean(selected),
    staleTime: 60_000,
  })
  const inspected = shape.data?.dataset && matchesDatasetDomain(shape.data.dataset, domainId) ? shape.data.dataset : undefined
  const completions = [
    ...datasets.map((one) => ({ label: one.slug, text: quote(one.slug), detail: one.name })),
    ...allFieldNodes(datasetFieldNodes((inspected?.columns ?? []).map(columnFromShape))).flatMap(node =>
      node.sql ? [{ label: node.path, text: node.sql, detail: fieldTypeLabel(node.column, t) }] : []),
    ...(inspected?.measures ?? []).map((one) => ({ label: one.name, text: quote(one.name) })),
    ...(inspected?.dataDefinitions ?? []).map((one) => ({ label: '@' + one.name, text: '@' + one.name, detail: t('datasets.dataDefinitions') })),
    ...(inspected ? shape.data?.sqlFunctions ?? [] : []).map((one) => ({ label: one.name, text: `${one.name}(`, detail: one.signature })),
    ...(inspected ? shape.data?.sqlFeatures ?? [] : []).map((one) => ({ label: one.name, text: one.name, detail: one.signature })),
  ]
  const starterFields = starter?.resultMode === 'aggregate' ? []
    : starter?.columns.filter((column) => column.show).slice(0, 6).map((column) => quote(column.name)) ?? []
  const initialSQL = starter
    ? `SELECT ${starterFields.join(', ') || 'COUNT(*) AS row_count'}\nFROM ${quote(starter.slug)}\nLIMIT 100`
    : ''
  const chooseDomain = (id: string) => {
    setSelected('')
    setParams((old) => {
      const next = new URLSearchParams(old)
      if (id || slug) next.set('domainId', id)
      else next.delete('domainId')
      return next
    }, { replace: true, state: location.state })
  }
  if (slug && seed.isPending) return <div className="wb-main"><Spinner /></div>

  return <div className="wb-main sql-workbench-page">
    <SQLWorkbench title={t('sql.datasetTitle')} scopeKey={`workbench:${home}`} runID={params.get('run') ?? ''}
      openRun={(run) => setParams((old) => { const next = new URLSearchParams(old); next.set('run', run); return next }, { state: location.state })}
      target={<><Link to={back?.id ? `${directory}/${encodeURIComponent(back.id)}` : directory}
        state={back ? { datasetDirectory: back.directory } : undefined}
        className="icon-btn" aria-label={t('sql.backToDatasets')} title={t('sql.backToDatasets')}><ChevronLeftIcon size={16} /></Link>
        <Field label={t('sql.scope')}><Select value={domainId} onChange={(event) => chooseDomain(event.target.value)}>
          <option value="">{t('datasets.standaloneDatasets')}</option>
          {domainId && !domains.data?.items.some((one) => one.id === domainId) ? <option value={domainId}>{domainId}</option> : null}
          {domains.data?.items.length ? <optgroup label={t('datasets.domain')}>
            {domains.data.items.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}
          </optgroup> : null}
        </Select></Field>
        {domains.isError ? <Button size="sm" onClick={() => void domains.refetch()}>{t('common.retry')}</Button> : null}
      </>}
      dialect="dataset" domainId={domainId || undefined} initialSQL={initialSQL}
      onLoadRun={(run) => chooseDomain(run.domainId ?? '')}
      completions={completions}
      api={{ submit: (input) => api.submitSQLRun({ ...input, groupId: home }), list: () => api.listSQLRuns({ groupId: home }),
        run: api.sqlRun, result: api.sqlResult, cancel: api.cancelSQLRun }}
      catalog={(insert) => <>
        <Input aria-label={t('datasets.searchLabel')} placeholder={t('datasets.searchPlaceholder')} value={filter} onChange={(event) => setFilter(event.target.value)} />
        {catalog.isPending ? <Spinner /> : null}
        {catalog.isError ? <p role="alert" className="field-error">{errorText(catalog.error)}</p> : null}
        {catalog.isSuccess && !catalog.hasNextPage && !datasets.length ? <p className="muted">{t('sql.noDatasetsInScope')}</p> : null}
        <ul className="sql-workbench-object-list">{datasets.map((one) => <li key={one.id}>
          <button type="button" className="btn btn-ghost btn-sm" aria-pressed={selected === one.slug} onClick={() => setSelected(one.slug)} title={one.slug}>{one.name}</button>
        </li>)}</ul>
        {catalog.hasNextPage ? <Button size="sm" disabled={catalog.isFetchingNextPage} onClick={() => void catalog.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
        {shape.isFetching ? <Spinner /> : shape.isError ? <p role="alert" className="field-error">{errorText(shape.error)}</p> : null}
        {inspected && selected ? <DatasetSQLFields key={selected} dataset={inspected}
          insertName={(name, literal) => insert(literal ? name : quote(name))} /> : null}
      </>} />
  </div>
}
