import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Card, Combobox, Field, InfoTip, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { TitleModel } from '@console/types'

async function listTitleProviders() {
  const first = await api.listProviders({ pageSize: 100 })
  const providers = new Map(first.items.map((provider) => [provider.id, provider]))
  for (let page = 2; page <= Math.ceil(first.total / first.pageSize); page++) {
    const next = await api.listProviders({ page, pageSize: first.pageSize })
    if (!next.items.length) break
    for (const provider of next.items) providers.set(provider.id, provider)
  }
  return [...providers.values()]
}

export function TitleModelSettings() {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const client = useQueryClient()
  const [draft, setDraft] = useState<TitleModel | null>(null)
  const [savedMessage, setSavedMessage] = useState(false)
  const [refreshError, setRefreshError] = useState('')
  const [reviewedVersion, setReviewedVersion] = useState<number>()

  const title = useQuery({ queryKey: ['title-model'], queryFn: api.titleModel })
  const providers = useQuery({ queryKey: ['providers', 'all'], queryFn: listTitleProviders, staleTime: 60_000 })
  const save = useMutation({
    mutationFn: api.saveTitleModel,
    onSuccess: (result) => {
      client.setQueryData(['title-model'], result)
      setDraft(null)
      setReviewedVersion(undefined)
      setSavedMessage(true)
    },
  })

  const saved = title.data?.model
  const current = draft ?? saved
  const provider = providers.data?.find((item) => item.id === current?.providerId)
  const models = provider?.models ?? []
  const modelId = current?.modelId ?? ''
  const providerId = current?.providerId ?? ''
  const savedProvider = providers.data?.find((item) => item.id === saved?.providerId)
  const savedModel = savedProvider?.models.find((model) => model.id === saved?.modelId)
  const missing = Boolean(providerId && (!provider || (modelId && !models.some((model) => model.id === modelId))))
  const loadError = (title.isError && !saved ? title.error : null) ?? (providers.isError ? providers.error : null)
  const pending = title.isPending || providers.isPending
  const conflict = (save.error instanceof ApiError && save.error.status === 409) ||
    Boolean(draft && saved && draft.version !== saved.version)
  const refreshing = Boolean(draft && title.isFetching)
  const blocked = !can('platform:settings:update') || pending || Boolean(loadError) || save.isPending || refreshing
  const valid = !providerId || Boolean(modelId && !missing)
  const changed = Boolean(draft && saved && (draft.providerId !== saved.providerId || draft.modelId !== saved.modelId))
  const fields = fieldText(save.error)

  const update = (next: Partial<TitleModel>) => {
    if (!current) return
    setDraft({ ...current, ...next })
    setSavedMessage(false)
    if (!conflict) save.reset()
  }

  const reloadVersion = async () => {
    setRefreshError('')
    const result = await title.refetch()
    if (result.isError || !result.data) {
      setRefreshError(errorText(result.error))
      return
    }
    const version = result.data.model.version
    setDraft((previous) => previous ? { ...previous, version } : null)
    setReviewedVersion(version)
    save.reset()
  }

  return <Card className="panel">
    <div className="form-stack">
      <div className="panel-header">
        <div className="heading-with-info">
          <h2 className="panel-title">{t('admin.titleModel.title')}</h2>
          <InfoTip label={t('admin.titleModel.title')}>{t('admin.titleModel.description')}</InfoTip>
        </div>
      </div>
      {pending && !loadError ? <p className="muted" role="status">{t('admin.titleModel.loading')}</p> : null}
      {loadError ? <div className="form-stack">
        <p className="field-error" role="alert">{errorText(loadError)}</p>
        <div><Button size="sm" onClick={() => {
          if (title.isError && !saved) void title.refetch()
          if (providers.isError) void providers.refetch()
        }}>{t('common.retry')}</Button></div>
      </div> : null}
      {current ? <div className="form-row">
        <Field label={t('admin.titleModel.selectProvider')} htmlFor="title-provider" error={fields.providerId}>
          <Select id="title-provider" value={providerId} disabled={blocked}
            onChange={(event) => update({ providerId: event.target.value, modelId: '' })}>
            <option value="">{t('admin.titleModel.none')}</option>
            {providerId && !provider ? <option value={providerId} disabled>{providerId}</option> : null}
            {(providers.data ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
          </Select>
        </Field>
        <Field label={t('admin.titleModel.selectModel')} htmlFor="title-model" error={fields.modelId}>
          <Combobox id="title-model" value={modelId} placeholder={t('admin.titleModel.chooseModel')}
            disabled={blocked || !provider || !models.length}
            onChange={(next) => update({ modelId: next })}
            options={[
              ...(modelId && !models.some((model) => model.id === modelId) ? [{ value: modelId, label: modelId, disabled: true }] : []),
              ...models.map((model) => ({ value: model.id, label: model.displayName || model.id, keywords: model.id })),
            ]} />
        </Field>
      </div> : null}
      {missing && !pending && !loadError ? <p className="field-error" role="alert">{t('admin.titleModel.unavailable')}</p> : null}
      {saved && reviewedVersion === saved.version && !conflict ? <p className="field-hint" role="status">
        {t('admin.titleModel.current', { model: saved.modelId ? savedModel?.displayName || saved.modelId : t('admin.titleModel.none') })}
      </p> : null}
      {conflict ? <div className="form-stack">
        <p className="field-error" role="alert">{t('admin.titleModel.conflict')}</p>
        {refreshError ? <p className="field-error" role="alert">{refreshError}</p> : null}
        <div><Button size="sm" loading={refreshing} onClick={() => void reloadVersion()}>{t('admin.titleModel.reload')}</Button></div>
      </div> : save.isError ? <p className="field-error" role="alert">
        {save.error instanceof ApiError ? errorText(save.error) : t('admin.titleModel.saveFailed')}
      </p> : null}
      <div className="panel-actions">
        <span className="muted" role="status">{savedMessage ? t('admin.titleModel.saved') : ''}</span>
        <Button variant="primary" size="sm" loading={save.isPending} disabled={blocked || conflict || !valid || !changed}
          onClick={() => { if (draft) save.mutate(draft) }}>{t('admin.titleModel.save')}</Button>
      </div>
    </div>
  </Card>
}
