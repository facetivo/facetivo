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
import { PlayIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { DataSource } from '@console/types'
import { DataSourceDialog } from '../components/datasource/DataSourceDialog'
import { SqlWorkbench } from '../components/datasource/SqlWorkbench'

const PAGE_SIZE = 20

export function DataSourcesPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<DataSource | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<DataSource | null>(null)
  // The connection whose statement box is open. Not a dialog over a row: a workbench is a place to
  // stay while a statement is rewritten, and a dialog would be dismissed by the first stray click.
  const [sqlTarget, setSqlTarget] = useState<DataSource | null>(null)

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebounced(search.trim())
      setPage(1)
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const listQuery = useQuery({
    queryKey: ['datasources', { debounced, page }],
    queryFn: () => api.listDataSources({ q: debounced || undefined, page, pageSize: PAGE_SIZE }),
    placeholderData: keepPreviousData,
  })

  // The engine list is server-side knowledge: a dialect added there shows up
  // here without a console change.
  const dialectQuery = useQuery({
    queryKey: ['dialects'],
    queryFn: api.dialects,
    staleTime: 5 * 60_000,
  })

  const deleteMutation = useMutation({
    mutationFn: (target: DataSource) => api.deleteDataSource(target.id, target.version),
    onSuccess: (_data, target) => {
      push('success', t('datasources.deleted'), target.name)
      setDeleteTarget(null)
      queryClient.invalidateQueries({ queryKey: ['datasources'] })
    },
    onError: (err) => push('error', t('datasources.saveFailed'), errorText(err)),
  })

  const sources = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0
  const dialects = dialectQuery.data?.items ?? []

  const closeDialog = () => {
    setCreating(false)
    setEditTarget(null)
  }

  return (
    <>
      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder={t('datasources.searchPlaceholder')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label={t('datasources.searchLabel')}
              />
            </div>
          </div>
          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              disabled={!can('data:datasources:create')}
              onClick={() => setCreating(true)}
            >
              {t('datasources.new')}
            </Button>
          </div>
        </div>

        {listQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : sources.length === 0 ? (
          <EmptyState
            title={debounced ? t('datasources.emptyFilteredTitle') : t('datasources.emptyTitle')}
            description={
              debounced
                ? t('datasources.emptyFilteredDescription')
                : t('datasources.emptyDescription')
            }
            action={
              debounced || !can('data:datasources:create') ? undefined : (
                <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
                  {t('datasources.new')}
                </Button>
              )
            }
          />
        ) : (
          <div className="access-list">
            {sources.map((source) => (
              <div
                className="access-row"
                key={source.id}
                onClick={() => can('data:datasources:update') && setEditTarget(source)}
              >
                <button
                  type="button"
                  className="access-row-main"
                  disabled={!can('data:datasources:update')}
                  onClick={(event) => {
                    event.stopPropagation()
                    setEditTarget(source)
                  }}
                >
                  <span className="access-row-name">
                    {source.name}
                    <span className="access-chip">{source.slug}</span>
                    <span className="access-chip">
                      {t(`dialect.${source.engine}` as MessageKey)}
                    </span>
                    {source.enabled ? null : (
                      <span className="access-chip">{t('datasources.disabled')}</span>
                    )}
                    {source.restricted ? (
                      <span className="access-chip">{t('datasources.restricted')}</span>
                    ) : null}
                  </span>
                  <span className="access-row-meta">
                    {source.database
                      ? t('datasources.location', {
                          host: source.host,
                          port: source.port,
                          database: source.database,
                        })
                      : t('datasources.locationAll', {
                          host: source.host,
                          port: source.port,
                        })}
                  </span>
                </button>
                <span className="access-row-meta" title={t('datasource.username')}>
                  {source.username}
                </span>
                {can('data:datasources:query') ? (
                  <IconButton
                    label={`${t('datasources.sqlAction')} · ${source.name}`}
                    onClick={(event) => {
                      event.stopPropagation()
                      setSqlTarget(source)
                    }}
                  >
                    <PlayIcon size={14} />
                  </IconButton>
                ) : null}
                {can('data:datasources:delete') ? (
                  <IconButton
                    label={`${t('common.delete')} ${source.name}`}
                    onClick={(event) => {
                      event.stopPropagation()
                      setDeleteTarget(source)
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

      <DataSourceDialog
        open={creating || Boolean(editTarget)}
        source={editTarget}
        dialects={dialects}
        onClose={closeDialog}
        onSaved={() => {
          queryClient.invalidateQueries({ queryKey: ['datasources'] })
          closeDialog()
        }}
        onDelete={(target) => {
          closeDialog()
          setDeleteTarget(target)
        }}
      />

      <SqlWorkbench source={sqlTarget} onClose={() => setSqlTarget(null)} />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title={t('datasources.deleteTitle')}
        description={deleteTarget?.name}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleteTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="modal-copy">{t('datasources.deleteBody')}</p>
      </Modal>
    </>
  )
}
