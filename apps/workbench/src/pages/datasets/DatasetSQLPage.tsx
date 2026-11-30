import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useLocation, useSearchParams } from 'react-router-dom'
import { Button, Field, Input, Select, Spinner } from '@console/components/ui'
import { ChevronLeftIcon } from '@console/components/icons'
import { SQLWorkbench } from '@console/components/sql/SQLWorkbench'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { DatasetSQLFields } from './DatasetSQLFields'
import type { DirectoryView } from './DatasetsPage'
import { useSpace } from '../../state/space'
import { nextPage, useLoaded } from '../../paging'

const quote = (name: string) => '"' + name.replaceAll('"', '""') + '"'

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
  const [domainId, setDomain] = useState(params.get('domainId') ?? '')
  const [filter, setFilter] = useState('')
  const [selected, setSelected] = useState(slug)
  const domains = useQuery({ queryKey: ['dataset-domains', 'workbench', home],
    queryFn: () => api.listDatasetDomains(home), staleTime: 60_000 })
  const catalog = useInfiniteQuery({
    queryKey: ['sql-datasets', home, domainId, filter],
    queryFn: ({ pageParam }) => api.listDatasets({
      home, domainId, q: filter, page: pageParam, pageSize: 40,
    }),
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const datasets = useLoaded(catalog.data).filter((one) => one.canQuery)
  const seed = useQuery({
    queryKey: ['dataset-sql-shape', home, slug],
    queryFn: () => api.datasetShape(slug, { group: home, expressions: true }),
    enabled: Boolean(slug),
    staleTime: 60_000,
  })
  const shape = useQuery({
    queryKey: ['dataset-sql-shape', home, selected],
    queryFn: () => api.datasetShape(selected, { group: home, expressions: true }),
    enabled: Boolean(selected),
    staleTime: 60_000,
  })
  const completions = [
    ...datasets.map((one) => ({ label: one.slug, text: quote(one.slug), detail: one.name })),
    ...(shape.data?.dataset.columns ?? []).map((one) => ({ label: one.name, text: quote(one.name), detail: one.type })),
    ...(shape.data?.dataset.measures ?? []).map((one) => ({ label: one.name, text: quote(one.name) })),
  ]
  const starterFields = seed.data?.dataset.columns.filter((column) => column.show).slice(0, 6).map((column) => quote(column.name)) ?? []
  const initialSQL = slug
    ? `SELECT ${starterFields.join(', ') || 'COUNT(*) AS row_count'}\nFROM ${quote(slug)}\nLIMIT 100`
    : ''
  const chooseDomain = (id: string) => {
    setDomain(id)
    setSelected('')
    setParams((old) => {
      const next = new URLSearchParams(old)
      if (id) next.set('domainId', id)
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
        {shape.data && selected ? <DatasetSQLFields key={selected} dataset={shape.data.dataset}
          insertName={(name) => insert(quote(name))} /> : null}
      </>} />
  </div>
}
