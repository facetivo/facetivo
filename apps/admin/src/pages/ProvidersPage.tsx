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
import { PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Provider } from '@console/types'
import { ProviderDialog } from '../components/provider/ProviderDialog'
import { TitleModelSettings } from '../components/provider/TitleModelSettings'
import '../components/resource-list.css'

const PAGE_SIZE = 20

export function ProvidersPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<Provider | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Provider | null>(null)

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebounced(search.trim())
      setPage(1)
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const listQuery = useQuery({
    queryKey: ['providers', { debounced, page }],
    queryFn: () => api.listProviders({ q: debounced || undefined, page, pageSize: PAGE_SIZE }),
    placeholderData: keepPreviousData,
  })

  const deleteMutation = useMutation({
    mutationFn: (target: Provider) => api.deleteProvider(target.id, target.version),
    onSuccess: (_data, target) => {
      push('success', t('providers.deleted'), target.name)
      setDeleteTarget(null)
      queryClient.invalidateQueries({ queryKey: ['providers'] })
    },
    onError: (err) => push('error', t('providers.saveFailed'), errorText(err)),
  })

  const providers = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0

  const closeDialog = () => {
    setCreating(false)
    setEditTarget(null)
  }

  return (
    <>
      <TitleModelSettings />

      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder={t('providers.searchPlaceholder')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label={t('providers.searchLabel')}
              />
            </div>
          </div>
          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              disabled={!can('ai:providers:create')}
              onClick={() => setCreating(true)}
            >
              {t('providers.new')}
            </Button>
          </div>
        </div>

        {listQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : listQuery.isError ? (
          <p className="field-error" role="alert">
            {errorText(listQuery.error)} <Button size="sm" onClick={() => void listQuery.refetch()}>{t('common.retry')}</Button>
          </p>
        ) : providers.length === 0 ? (
          <EmptyState
            title={debounced ? t('providers.emptyFilteredTitle') : t('providers.emptyTitle')}
            description={
              debounced
                ? t('providers.emptyFilteredDescription')
                : t('providers.emptyDescription')
            }
          />
        ) : (
          <div className="access-list admin-resource-list">
            {providers.map((provider) => (
              <div
                className="access-row access-row-clickable admin-resource-row"
                key={provider.id}
              >
                <button
                  type="button"
                  className="access-row-main"
                  disabled={!can('ai:providers:update')}
                  onClick={(event) => {
                    event.stopPropagation()
                    setEditTarget(provider)
                  }}
                >
                  <span className="admin-resource-identity">
                    <span className="access-row-name admin-resource-name" title={provider.name}>{provider.name}</span>
                    {provider.slug !== provider.name ? <code className="admin-resource-slug" title={provider.slug}>{provider.slug}</code> : null}
                  </span>
                  {!provider.enabled ? <span className="access-chip">{t('providers.disabled')}</span> : null}
                  <span className="access-row-meta admin-resource-kind">
                    {t('providers.modelsCount', { count: provider.models.length })}
                  </span>
                  <span className="access-row-meta admin-resource-endpoint" title={provider.kind === 'bedrock' ? provider.region : provider.baseUrl}>
                    {provider.kind === 'bedrock'
                      ? provider.region
                      : provider.baseUrl}
                  </span>
                </button>
                {can('ai:providers:delete') ? (
                  <IconButton
                    label={`${t('common.delete')} ${provider.name}`}
                    onClick={(event) => {
                      event.stopPropagation()
                      setDeleteTarget(provider)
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

      {creating || editTarget ? <ProviderDialog
        provider={editTarget}
        onClose={closeDialog}
        onSaved={() => {
          queryClient.invalidateQueries({ queryKey: ['providers'] })
          closeDialog()
        }}
        onDelete={(target) => {
          closeDialog()
          setDeleteTarget(target)
        }}
      /> : null}

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title={t('providers.deleteTitle')}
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
        <p className="modal-copy">{t('providers.deleteBody')}</p>
      </Modal>
    </>
  )
}
