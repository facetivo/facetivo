import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  EmptyState,
  IconButton,
  Modal,
  Pagination,
  Spinner,
} from '@console/components/ui'
import { ArrowUpRightIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { datasetFileOf, download } from '@console/components/dataset/DatasetPort'
import { api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Dataset } from '@console/types'
import { DatasetEditor } from '@console/components/dataset/DatasetEditor'

const PAGE_SIZE = 20

/**
 * The semantic layer as a list of what has been described.
 *
 * The row says which connection a dataset lives in and how many columns and measures it carries,
 * because that is the shape of the answer somebody would get from it — not where the table is.
 */
export function DatasetsPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<Dataset | null>(null)

  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [page, setPage] = useState(1)
  const [deleteTarget, setDeleteTarget] = useState<Dataset | null>(null)

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebounced(search.trim())
      setPage(1)
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const listQuery = useQuery({
    queryKey: ['datasets', { debounced, page }],
    queryFn: () => api.listDatasets({ q: debounced || undefined, page, pageSize: PAGE_SIZE }),
    placeholderData: keepPreviousData,
  })

  const deleteMutation = useMutation({
    mutationFn: (target: Dataset) => api.deleteDataset(target.id, target.version),
    onSuccess: (_data, target) => {
      push('success', t('datasets.deleted'), target.name)
      setDeleteTarget(null)
      queryClient.invalidateQueries({ queryKey: ['datasets'] })
    },
    onError: (err) => push('error', t('datasets.saveFailed'), errorText(err)),
  })

  const datasets = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0

  // The connection picker needs the connections, under a key of its own so the rows it holds are
  // the whole list rather than the page the table next door is on.
  const sourceQuery = useQuery({
    queryKey: ['datasources', 'for-dataset'],
    queryFn: () => api.listDataSources({ pageSize: 100 }),
    staleTime: 30_000,
  })

  return (
    <>
      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder={t('datasets.searchPlaceholder')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label={t('datasets.searchLabel')}
              />
            </div>
          </div>
          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              disabled={!can('data:datasets:create')}
              onClick={() => setCreating(true)}
            >
              {t('datasets.new')}
            </Button>
          </div>
        </div>

        {listQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : datasets.length === 0 ? (
          <EmptyState
            title={debounced ? t('datasets.emptyFilteredTitle') : t('datasets.emptyTitle')}
            description={
              debounced ? t('datasets.emptyFilteredDescription') : t('datasets.emptyDescription')
            }
            action={
              debounced || !can('data:datasets:create') ? undefined : (
                <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
                  {t('datasets.new')}
                </Button>
              )
            }
          />
        ) : (
          <div className="access-list">
            {datasets.map((dataset) => (
              <div
                className="access-row"
                key={dataset.id}
                onClick={() => can('data:datasets:update') && setEditTarget(dataset)}
              >
                <button
                  type="button"
                  className="access-row-main"
                  disabled={!can('data:datasets:update')}
                  onClick={(event) => {
                    event.stopPropagation()
                    setEditTarget(dataset)
                  }}
                >
                  <span className="access-row-name">
                    {dataset.name}
                    <span className="access-chip">
                      {dataset.kind === 'virtual'
                        ? t('datasets.kindVirtual')
                        : t('datasets.kindPhysical')}
                    </span>
                    {dataset.enabled ? null : (
                      <span className="access-chip">{t('datasets.disabled')}</span>
                    )}
                    {dataset.restricted ? (
                      <span className="access-chip">{t('datasets.tabAccess')}</span>
                    ) : null}
                    {/* Where it was made decides whether it can ever be shared, so the list says
                        it before somebody opens the access tab looking for a way to. */}
                    {dataset.origin === 'workbench' ? (
                      <span className="access-chip">{t('datasets.originWorkbench')}</span>
                    ) : null}
                  </span>
                  <span className="access-row-meta">
                    {dataset.dataSourceName}
                    {' · '}
                    {dataset.columnCount} {t('datasets.columns')}
                    {' · '}
                    {dataset.measureCount} {t('datasets.measures')}
                  </span>
                </button>
                <span className="access-row-meta">{dataset.slug}</span>
                <IconButton
                  label={`${t('datasets.export')} ${dataset.name}`}
                  onClick={(event) => {
                    event.stopPropagation()
                    void api.dataset(dataset.id).then(({ dataset: full }) =>
                      download(datasetFileOf(full)),
                    )
                  }}
                >
                  <ArrowUpRightIcon size={14} />
                </IconButton>
                {can('data:datasets:delete') ? (
                  <IconButton
                    label={`${t('common.delete')} ${dataset.name}`}
                    onClick={(event) => {
                      event.stopPropagation()
                      setDeleteTarget(dataset)
                    }}
                  >
                    <TrashIcon size={14} />
                  </IconButton>
                ) : null}
              </div>
            ))}
          </div>
        )}
        {total > 0 ? (
          <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
        ) : null}
      </div>


      <DatasetEditor
        open={creating || Boolean(editTarget)}
        origin="admin"
        canWrite={can('data:datasets:create') || can('data:datasets:update')}
        dataset={editTarget}
        sources={sourceQuery.data?.items ?? []}
        onClose={() => {
          setCreating(false)
          setEditTarget(null)
        }}
        onSaved={() => {
          setCreating(false)
          setEditTarget(null)
          queryClient.invalidateQueries({ queryKey: ['datasets'] })
        }}
        onDelete={(target) => {
          setCreating(false)
          setEditTarget(null)
          setDeleteTarget(target)
        }}
      />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        size="sm"
        title={deleteTarget?.name ?? ''}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleteTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="muted">{deleteTarget?.dataSourceName}</p>
      </Modal>
    </>
  )
}
