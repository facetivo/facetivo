import { useEffect, useRef, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  Card,
  Combobox,
  EmptyState,
  Field,
  IconButton,
  Modal,
  Pagination,
  Select,
  Spinner,
} from '@console/components/ui'
import { PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Provider, TitleModel } from '@console/types'
import { ProviderDialog } from '../components/provider/ProviderDialog'

const PAGE_SIZE = 20

export function ProvidersPage() {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<Provider | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Provider | null>(null)

  const [titleProvider, setTitleProvider] = useState('')
  const [titleModelId, setTitleModelId] = useState('')
  const [titleVersion, setTitleVersion] = useState(0)
  const [titleFields, setTitleFields] = useState<Record<string, string>>({})
  const [titleError, setTitleError] = useState('')
  const [titleSaved, setTitleSaved] = useState(false)
  const titleLoaded = useRef(false)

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

  // The conversation-title picker names a provider, so it needs every one of them rather than the
  // page the table is on. Its own key: the same rows read for a different question.
  const allQuery = useQuery({
    queryKey: ['providers', 'all'],
    queryFn: () => api.listProviders({ pageSize: 100 }),
    staleTime: 60_000,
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
  const everyProvider = allQuery.data?.items ?? []

  const titleQuery = useQuery({ queryKey: ['title-model'], queryFn: api.titleModel })

  // Loaded once: a background refetch must not overwrite a pick that has not
  // been saved yet.
  useEffect(() => {
    const saved = titleQuery.data?.model
    if (!saved || titleLoaded.current) return
    titleLoaded.current = true
    setTitleProvider(saved.providerId)
    setTitleModelId(saved.modelId)
    setTitleVersion(saved.version)
  }, [titleQuery.data])

  const titleMutation = useMutation({
    mutationFn: (payload: TitleModel) => api.saveTitleModel(payload),
    onSuccess: (data) => {
      setTitleProvider(data.model.providerId)
      setTitleModelId(data.model.modelId)
      setTitleVersion(data.model.version)
      setTitleFields({})
      setTitleError('')
      setTitleSaved(true)
      queryClient.invalidateQueries({ queryKey: ['title-model'] })
    },
    onError: (err) => {
      setTitleSaved(false)
      setTitleError(err instanceof ApiError ? errorText(err) : t('admin.titleModel.saveFailed'))
      setTitleFields(fieldText(err))
    },
  })

  const titleModels = everyProvider.find((provider) => provider.id === titleProvider)?.models ?? []

  const saveTitle = () => {
    setTitleSaved(false)
    titleMutation.mutate({
      providerId: titleProvider,
      modelId: titleProvider ? titleModelId : '',
      version: titleVersion,
    })
  }

  const closeDialog = () => {
    setCreating(false)
    setEditTarget(null)
  }

  return (
    <>
      <Card className="panel">
        <div className="form-stack">
          <div className="panel-header">
            <div>
              <h2 className="panel-title">{t('admin.titleModel.title')}</h2>
              <p className="panel-subtitle">{t('admin.titleModel.description')}</p>
            </div>
          </div>

          <div className="form-row">
            <Field
              label={t('admin.titleModel.selectProvider')}
              htmlFor="title-provider"
              error={titleFields.providerId}
            >
              <Select
                id="title-provider"
                value={titleProvider}
                disabled={titleQuery.isPending || !can('platform:settings:update')}
                onChange={(event) => {
                  setTitleProvider(event.target.value)
                  setTitleModelId('')
                  setTitleSaved(false)
                }}
              >
                <option value="">{t('admin.titleModel.none')}</option>
                {everyProvider.map((provider) => (
                  <option key={provider.id} value={provider.id}>
                    {provider.name}
                  </option>
                ))}
              </Select>
            </Field>

            <Field
              label={t('admin.titleModel.selectModel')}
              htmlFor="title-model"
              error={titleFields.modelId}
            >
              <Combobox
                id="title-model"
                value={titleModelId}
                disabled={
                  !titleProvider || titleQuery.isPending || !can('platform:settings:update')
                }
                onChange={(next) => {
                  setTitleModelId(next)
                  setTitleSaved(false)
                }}
                options={[
                  { value: '', label: '—' },
                  ...titleModels.map((model) => ({
                    value: model.id,
                    label: model.displayName || model.id,
                    keywords: model.id,
                  })),
                ]}
              />
            </Field>
          </div>

          {titleError ? (
            <p className="field-error" role="alert">
              {titleError}
            </p>
          ) : null}

          <div className="panel-actions">
            <span className="muted">{titleSaved ? t('admin.titleModel.saved') : ''}</span>
            <Button
              variant="primary"
              size="sm"
              loading={titleMutation.isPending}
              disabled={!can('platform:settings:update') || titleQuery.isPending}
              onClick={saveTitle}
            >
              {t('admin.titleModel.save')}
            </Button>
          </div>
        </div>
      </Card>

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
                  <span className="access-row-meta">
                    {provider.kind === 'bedrock'
                      ? provider.region
                      : provider.baseUrl}
                  </span>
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
        {total > 0 ? (
          <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
        ) : null}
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
