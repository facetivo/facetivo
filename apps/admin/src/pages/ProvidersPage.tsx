import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, EmptyState, IconButton, Modal, Spinner } from '@console/components/ui'
import { PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Provider } from '@console/types'
import { ProviderDialog } from '../components/provider/ProviderDialog'

export function ProvidersPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<Provider | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Provider | null>(null)

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(search.trim()), 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const listQuery = useQuery({
    queryKey: ['providers', { debounced }],
    queryFn: () => api.listProviders({ q: debounced || undefined, pageSize: 100 }),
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
        ) : providers.length === 0 ? (
          <EmptyState
            title={debounced ? t('providers.emptyFilteredTitle') : t('providers.emptyTitle')}
            description={
              debounced
                ? t('providers.emptyFilteredDescription')
                : t('providers.emptyDescription')
            }
            action={
              debounced || !can('ai:providers:create') ? undefined : (
                <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
                  {t('providers.new')}
                </Button>
              )
            }
          />
        ) : (
          <div className="access-list">
            {providers.map((provider) => (
              <div
                className="access-row"
                key={provider.id}
                onClick={() => can('ai:providers:update') && setEditTarget(provider)}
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
                  <span className="access-row-name">
                    {provider.name}
                    <span className="access-chip">{provider.slug}</span>
                    {provider.enabled ? null : (
                      <span className="access-chip">{t('providers.disabled')}</span>
                    )}
                  </span>
                  <span className="access-row-meta">{provider.baseUrl}</span>
                </button>
                <span className="access-row-meta">
                  {t('providers.modelsCount', { count: provider.models.length })}
                </span>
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
      </div>

      <ProviderDialog
        open={creating || Boolean(editTarget)}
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
      />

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
