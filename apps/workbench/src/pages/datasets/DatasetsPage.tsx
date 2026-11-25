import { useEffect, useMemo, useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, EmptyState, Field, Modal, Select, Spinner, Tabs } from '@console/components/ui'
import type { Dataset } from '@console/types'
import { SearchIcon } from '@console/components/icons'
import LoadMore from '../../components/LoadMore'
import { nextPage, useLoaded } from '../../paging'
import { PageHead } from '../shell/Pane'
import { useSpace } from '../../state/space'

const PAGE_SIZE = 20

export function DatasetsPage() {
  const { t } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()
  const { id } = useParams<{ id?: string }>()
  const home = space.homeKey
  const [filter, setFilter] = useState('')
  const [query, setQuery] = useState('')
  const [sourceId, setSourceId] = useState('')
  const [pane, setPane] = useState<'about' | 'columns' | 'measures'>('about')

  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(filter.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [filter])

  const sourcesQuery = useQuery({
    queryKey: ['datasources', 'for-dataset'],
    queryFn: () => api.listDataSources({ pageSize: 100 }),
    staleTime: 60_000,
  })
  const listQuery = useInfiniteQuery({
    queryKey: ['datasets', 'workbench', home, sourceId, query],
    queryFn: ({ pageParam }) =>
      api.listDatasets({
        home,
        q: query,
        dataSourceId: sourceId || undefined,
        page: pageParam,
        pageSize: PAGE_SIZE,
      }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const loaded = useLoaded(listQuery.data)
  const { filed, shared } = useMemo(() => ({
    filed: loaded.filter((one) => one.provenance?.owned),
    shared: loaded.filter((one) => !one.provenance?.owned),
  }), [loaded])
  const narrowed = query !== '' || sourceId !== ''

  const detailQuery = useQuery({
    queryKey: ['dataset', 'catalog', id, home],
    queryFn: () => api.dataset(id!, { group: home }),
    enabled: Boolean(id),
  })
  const detail = detailQuery.data?.dataset ?? null
  const close = () => navigate(space.href('/datasets'))
  const originOf = (dataset: Dataset) => dataset.groupId
    ? dataset.provenance?.groupName || t('datasets.originGroupUnknown')
    : t('datasets.noSpaceAssigned')
  const bound = (value: number | null | undefined) => value ? `${value} s` : t('datasets.defaultBound')

  const rows = (list: Dataset[]) => (
    <div className="wb-dataset-list">
      {list.map((dataset) => (
        <button
          type="button"
          className="wb-dataset-row"
          key={dataset.id}
          onClick={() => {
            setPane('about')
            navigate(space.href(`/datasets/${dataset.id}`))
          }}
        >
          <span className="wb-dataset-name">
            {dataset.name}
            {!dataset.provenance?.owned ? (
              <span className="wb-dataset-tag">{originOf(dataset)}</span>
            ) : null}
          </span>
          <span className="wb-dataset-source">{dataset.dataSourceName || '—'}</span>
          <span className="wb-dataset-count">{dataset.columnCount} {t('datasets.columns')}</span>
          <span className="wb-dataset-count">{dataset.measureCount} {t('datasets.measures')}</span>
        </button>
      ))}
    </div>
  )

  return (
    <main className="wb-main">
      <PageHead action={
        <div className="wb-band-tools">
          {(sourcesQuery.data?.items.length ?? 0) > 1 ? (
            <Select
              aria-label={t('datasets.dataSource')}
              value={sourceId}
              onChange={(event) => setSourceId(event.target.value)}
            >
              <option value="">{t('datasets.allSources')}</option>
              {(sourcesQuery.data?.items ?? []).map((one) => (
                <option key={one.id} value={one.id}>{one.name}</option>
              ))}
            </Select>
          ) : null}
          <label className="wb-band-search">
            <SearchIcon size={14} />
            <input
              value={filter}
              aria-label={t('datasets.searchLabel')}
              placeholder={t('datasets.searchPlaceholder')}
              onChange={(event) => setFilter(event.target.value)}
            />
          </label>
        </div>
      }>
        <h1 className="wb-page-title">{t('nav.datasets')}</h1>
      </PageHead>

      <div className="wb-view">
        <div className="content">
          {listQuery.isPending ? (
            <div className="panel-loading"><Spinner /></div>
          ) : listQuery.isError && loaded.length === 0 ? (
            <div className="dialog-stack" role="alert">
              <EmptyState title={t('datasets.catalogLoadError')} description={listQuery.error.message} />
              <Button variant="ghost" onClick={() => void listQuery.refetch()}>{t('common.retry')}</Button>
            </div>
          ) : loaded.length === 0 ? (
            <EmptyState
              title={t(narrowed ? 'datasets.emptyFiltered' : 'datasets.workbenchEmptyTitle')}
              description={t(narrowed ? 'datasets.emptyFilteredHint' : 'datasets.workbenchEmptyDescription')}
            />
          ) : (
            <>
              {filed.length > 0 ? (
                <section className="wb-dataset-group">
                  <h2 className="wb-dataset-group-title">{t('spaces.owned')}</h2>
                  {rows(filed)}
                </section>
              ) : null}
              {shared.length > 0 ? (
                <section className="wb-dataset-group">
                  <h2 className="wb-dataset-group-title">{t('spaces.granted')}</h2>
                  {rows(shared)}
                </section>
              ) : null}
              {listQuery.isError ? (
                <div className="dialog-stack" role="alert">
                  <p>{listQuery.error.message}</p>
                  <Button variant="ghost" onClick={() => {
                    if (listQuery.isFetchNextPageError) void listQuery.fetchNextPage()
                    else void listQuery.refetch()
                  }}>{t('common.retry')}</Button>
                </div>
              ) : listQuery.hasNextPage ? (
                <LoadMore fetching={listQuery.isFetchingNextPage} onReach={() => void listQuery.fetchNextPage()} />
              ) : null}
            </>
          )}
        </div>
      </div>

      <Modal
        open={Boolean(id)}
        onClose={close}
        size="xl"
        title={detail?.name || t('datasets.detailTitle')}
        description={detail ? `${detail.dataSourceName || originOf(detail)} · ${detail.columnCount} ${t('datasets.columns')}` : undefined}
        footer={<Button variant="ghost" onClick={close}>{t('common.close')}</Button>}
      >
        {detailQuery.isPending ? (
          <div className="panel-loading"><Spinner /></div>
        ) : detailQuery.isError ? (
          <div className="dialog-stack" role="alert">
            <EmptyState title={t('datasets.detailLoadError')} description={detailQuery.error.message} />
            <Button variant="ghost" onClick={() => void detailQuery.refetch()}>{t('common.retry')}</Button>
          </div>
        ) : detail ? (
          <div className="dialog-stack">
            <Tabs
              value={pane}
              onChange={setPane}
              label={t('datasets.tabs')}
              items={[
                { value: 'about', label: t('datasets.tabSource') },
                { value: 'columns', label: `${t('datasets.tabColumns')} (${detail.columnCount})` },
                { value: 'measures', label: `${t('datasets.tabMeasures')} (${detail.measureCount})` },
              ]}
            />
            {!detail.canQuery ? <p className="muted">{t('datasets.notQueryableHere')}</p> : null}
            {pane === 'about' ? (
              <div className="dataset-form">
                <div className="form-row">
                  <Field label={t('datasets.group')}><p>{originOf(detail)}</p></Field>
                  <Field label={t('datasets.dataSource')}><p>{detail.dataSourceName || '—'}</p></Field>
                </div>
                <div className="form-row">
                  <Field label={t('datasets.slug')}><p>{detail.slug}</p></Field>
                </div>
                <div className="form-row">
                  <Field label={t('datasets.queryTimeout')}><p>{bound(detail.queryTimeoutSeconds)}</p></Field>
                  <Field label={t('datasets.answerTtl')}><p>{bound(detail.answerTtlSeconds)}</p></Field>
                </div>
                <div className="form-row">
                  <Field label={t('datasets.refresh')}><p>{bound(detail.refreshSeconds)}</p></Field>
                  <Field label={t('datasets.tabAccess')}>
                    <p>{t(detail.restricted ? 'datasets.tabAccess' : 'datasets.publicHint')}</p>
                  </Field>
                </div>
                <Field label={t('datasets.description')}><p>{detail.description || '—'}</p></Field>
              </div>
            ) : null}
            {pane === 'columns' ? (
              <table className="table">
                <thead><tr>
                  <th>{t('datasets.columnName')}</th>
                  <th>{t('datasets.columnType')}</th>
                  <th>{t('datasets.columnRole')}</th>
                </tr></thead>
                <tbody>
                  {detail.columns.map((column) => (
                    <tr key={column.name}>
                      <td>{column.name}</td>
                      <td>{column.dataType}</td>
                      <td>{[
                        column.dimension ? t('datasets.dimension') : '',
                        column.aggregatable ? t('datasets.aggregatable') : '',
                        column.temporal ? t('datasets.temporal') : '',
                      ].filter(Boolean).join(' · ')}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : null}
            {pane === 'measures' ? (
              <table className="table">
                <thead><tr>
                  <th>{t('datasets.measureName')}</th>
                  <th>{t('datasets.measureExpression')}</th>
                </tr></thead>
                <tbody>
                  {detail.measures.map((measure) => (
                    <tr key={measure.name}><td>{measure.name}</td><td>{measure.expression}</td></tr>
                  ))}
                </tbody>
              </table>
            ) : null}
          </div>
        ) : null}
      </Modal>
    </main>
  )
}
