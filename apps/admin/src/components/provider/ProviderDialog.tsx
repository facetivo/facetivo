import { httpURL, resourceSlug } from '@console/lib/validation'
import { useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button, Field, InfoTip, Input, Modal, Select, Tabs, Toggle, cn } from '@console/components/ui'
import { PlusIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { ApiError, adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import { YamlEditor } from './YamlEditor'
import { useDraftDismissal } from '../useDraftDismissal'
import type {
  Provider,
  ProviderKind,
  ProviderModel,
  ReasoningEffort,
  UpdateProviderPayload,
} from '@console/types'
import './provider-dialog.css'

type Tab = 'connection' | 'models'

const efforts: { value: ReasoningEffort; key: MessageKey }[] = [
  { value: '', key: 'provider.effortDefault' },
  { value: 'low', key: 'provider.effortLow' },
  { value: 'medium', key: 'provider.effortMedium' },
  { value: 'high', key: 'provider.effortHigh' },
  { value: 'xhigh', key: 'provider.effortXHigh' },
  { value: 'max', key: 'provider.effortMax' },
]

// Candidate tiers for the "+" menu. The model keeps only the ones an operator
// picks, because the same upstream model is offered at different budgets.
const WINDOW_CANDIDATES = [
  { label: '32K', value: 32768 },
  { label: '64K', value: 65536 },
  { label: '128K', value: 131072 },
  { label: '200K', value: 200000 },
  { label: '256K', value: 262144 },
  { label: '512K', value: 524288 },
  { label: '1M', value: 1048576 },
  { label: '2M', value: 2097152 },
]

const OUTPUT_PRESETS = [
  { label: '4K', value: 4096 },
  { label: '8K', value: 8192 },
  { label: '16K', value: 16384 },
  { label: '32K', value: 32768 },
  { label: '64K', value: 65536 },
  { label: '128K', value: 131072 },
]

function blankModel(id: string): ProviderModel {
  return {
    id,
    displayName: '',
    contextWindows: [],
    maxOutputTokens: 0,
    reasoningEfforts: [],
    tools: true,
    vision: false,
    enabled: true,
  }
}

export function ProviderDialog({
  provider,
  onClose,
  onSaved,
  onDelete,
}: {
  provider: Provider | null
  onClose: () => void
  onSaved: () => void
  onDelete: (provider: Provider) => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()

  const [tab, setTab] = useState<Tab>('connection')
  const [slug, setSlug] = useState(provider?.slug ?? '')
  const [name, setName] = useState(provider?.name ?? '')
  const [kind, setKind] = useState<ProviderKind>(provider?.kind ?? 'openai')
  const [reasoning, setReasoning] = useState(provider?.reasoning ?? '')
  const [cache, setCache] = useState(provider?.cache ?? false)
  const [region, setRegion] = useState(provider?.region ?? '')
  const [baseUrl, setBaseUrl] = useState(provider?.baseUrl ?? '')
  const [apiKey, setApiKey] = useState('')
  const [clearCredential, setClearCredential] = useState(false)
  const [models, setModels] = useState<ProviderModel[]>(provider?.models ?? [])
  const [enabled, setEnabled] = useState(provider?.enabled ?? true)
  const [modelDraft, setModelDraft] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const dirty = slug !== (provider?.slug ?? '') || name !== (provider?.name ?? '') ||
    kind !== (provider?.kind ?? 'openai') || reasoning !== (provider?.reasoning ?? '') || cache !== (provider?.cache ?? false) ||
    region !== (provider?.region ?? '') || baseUrl !== (provider?.baseUrl ?? '') || Boolean(apiKey) || clearCredential ||
    enabled !== (provider?.enabled ?? true) || Boolean(modelDraft) || JSON.stringify(models) !== JSON.stringify(provider?.models ?? [])
  const dismissal = useDraftDismissal(dirty, saving, onClose)

  const testMutation = useMutation({ mutationFn: api.testProvider })
  const probe = testMutation.data

  // Works before the provider exists: it probes with what is on screen, so a new
  // endpoint can be configured in one pass instead of save → reopen → discover.
  const discoveryInput: Parameters<typeof api.discoverDraft>[0] = {
    kind,
    baseUrl: baseUrl.trim(),
    region: region.trim() || undefined,
    apiKey: clearCredential ? undefined : apiKey.trim() || undefined,
    providerId: clearCredential ? undefined : provider?.id,
  }
  const discoveryKey = JSON.stringify(discoveryInput)
  const currentDiscovery = useRef(discoveryKey)
  currentDiscovery.current = discoveryKey
  const discoverMutation = useMutation({ mutationFn: api.discoverDraft })
  const [discoveryCount, setDiscoveryCount] = useState<number>()
  const matchesDiscovery = JSON.stringify(discoverMutation.variables) === discoveryKey
  const discoveryError = discoverMutation.isError && matchesDiscovery
    ? errorText(discoverMutation.error) : undefined
  const discover = () => {
    setDiscoveryCount(undefined)
    discoverMutation.mutate(discoveryInput, {
      onSuccess: ({ items }) => {
        if (currentDiscovery.current !== discoveryKey) return
        const discovered = [...new Set(items.map((item) => item.id))]
        setModels((current) => {
          const existing = new Set(current.map((model) => model.id))
          return [...current, ...discovered.filter((id) => !existing.has(id)).map(blankModel)]
        })
        setDiscoveryCount(discovered.length)
      },
    })
  }

  const updateModel = (id: string, patch: Partial<ProviderModel>) => {
    setModels((current) => current.map((model) => (model.id === id ? { ...model, ...patch } : model)))
  }

  const addModel = () => {
    const id = modelDraft.trim()
    if (!id || models.some((model) => model.id === id)) return
    setModels((current) => [...current, blankModel(id)])
    setModelDraft('')
  }

  const validation = {
    slug: !resourceSlug.test(slug.trim()) ? t(slug.trim() ? 'validation.slug' : 'validation.required') : undefined,
    name: !name.trim() ? t('validation.required') : Array.from(name.trim()).length > 80 ? t('validation.maxLength', { count: 80 }) : undefined,
    region: kind === 'bedrock' && !region.trim() ? t('validation.required') : undefined,
    baseUrl: baseUrl.trim() ? (!httpURL(baseUrl) ? t('validation.url') : undefined)
      : kind !== 'bedrock' ? t('validation.required') : undefined,
    apiKey: kind === 'openai' && !provider && !apiKey.trim() ? t('validation.required') : undefined,
  }

  const save = async () => {
    const next = Object.fromEntries(Object.entries(validation).filter((entry): entry is [string, string] => Boolean(entry[1])))
    if (Object.keys(next).length > 0) {
      setFields(next)
      setTab('connection')
      return
    }

    setFields({})
    setError('')
    setSaving(true)
    try {
      if (provider) {
        const payload: UpdateProviderPayload = { expectedVersion: provider.version }
        if (slug.trim() !== provider.slug) payload.slug = slug.trim()
        if (name.trim() !== provider.name) payload.name = name.trim()
        if (kind !== provider.kind) payload.kind = kind
        if (reasoning !== provider.reasoning) payload.reasoning = reasoning
        if (cache !== provider.cache) payload.cache = cache
        if (baseUrl.trim() !== provider.baseUrl) payload.baseUrl = baseUrl.trim()
        if (region.trim() !== (provider.region ?? '')) payload.region = region.trim()
        if (enabled !== provider.enabled) payload.enabled = enabled
        if (models !== provider.models) payload.models = models
        if (clearCredential) payload.apiKey = ''
        else if (apiKey.trim()) payload.apiKey = apiKey.trim()
        await api.updateProvider(provider.id, payload)
        push('success', t('providers.updated'), name.trim())
      } else {
        await api.createProvider({
          slug: slug.trim(),
          name: name.trim(),
          kind,
          reasoning,
          cache,
          baseUrl: baseUrl.trim(),
          region: region.trim(),
          apiKey: apiKey.trim(),
          models,
          enabled,
        })
        push('success', t('providers.created'), name.trim())
      }
      onSaved()
    } catch (err) {
      if (err instanceof ApiError) {
        setError(errorText(err))
        setFields(fieldText(err))
        if (Object.keys(err.fields).some((key) => key !== 'models')) setTab('connection')
      } else {
        setError(t('providers.saveFailed'))
      }
    } finally {
      setSaving(false)
    }
  }

  const canWrite = provider ? can('ai:providers:update') : can('ai:providers:create')
  return (<>
    <Modal
      open
      busy={saving}
      onClose={dismissal.requestClose}
      size="lg"
      title={provider ? provider.name : t('providers.new')}
      description={provider ? provider.slug : undefined}
      footer={
        <>
          {provider && can('ai:providers:delete') ? (
            <Button variant="ghost" className="btn-danger-text" disabled={saving} onClick={() => onDelete(provider)}>
              {t('common.delete')}
            </Button>
          ) : (
            <span />
          )}
          <Button variant="ghost" onClick={dismissal.requestClose} disabled={saving}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={saving} disabled={!canWrite || (matchesDiscovery && discoverMutation.isPending)} onClick={save}>
            {provider ? t('common.saveChanges') : t('provider.create')}
          </Button>
        </>
      }
    >
      <fieldset className="dialog-stack provider-dialog-fields" disabled={saving}>
        <Tabs
          value={tab}
          onChange={(value) => setTab(value)}
          label={provider?.name ?? t('providers.new')}
          items={[
            { value: 'connection', label: t('provider.tabConnection') },
            { value: 'models', label: t('provider.tabModels') },
          ]}
        />

        {tab === 'connection' ? (
          <>
            <div className="form-row">
              <Field label={t('provider.name')} htmlFor="provider-name" error={fields.name} validation={validation.name}>
                <Input
                  id="provider-name" required
                  value={name}
                  invalid={Boolean(fields.name)}
                  onChange={(event) => { setName(event.target.value); setFields((current) => ({ ...current, name: '' })) }}
                  autoComplete="off"
                />
              </Field>
              <Field
                label={t('provider.slug')}
                htmlFor="provider-slug"
                help={t('provider.slugHint')}
                error={fields.slug} validation={validation.slug}
              >
                <Input
                  id="provider-slug" required
                  value={slug}
                  invalid={Boolean(fields.slug)}
                  onChange={(event) => { setSlug(event.target.value); setFields((current) => ({ ...current, slug: '' })) }}
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                />
              </Field>
            </div>

            <div className="form-row">
              <Field label={t('provider.kind')} htmlFor="provider-kind" help={t('provider.kindHint')}>
                <Select
                  id="provider-kind"
                  value={kind}
                  onChange={(event) => setKind(event.target.value as ProviderKind)}
                >
                  <option value="openai">{t('provider.kindOpenAI')}</option>
                  <option value="bedrock">{t('provider.kindBedrock')}</option>
                </Select>
              </Field>
              {kind === 'bedrock' ? (
                <Field
                  label={t('provider.region')}
                  htmlFor="provider-region"
                  help={t('provider.regionHint')}
                  error={fields.region} validation={validation.region}
                >
                  <Input
                    id="provider-region" required
                    value={region}
                    invalid={Boolean(fields.region)}
                    placeholder="us-east-1"
                    onChange={(event) => { setRegion(event.target.value); setFields((current) => ({ ...current, region: '' })) }}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </Field>
              ) : (
                <span />
              )}
            </div>

            {kind === 'bedrock' ? (
              <Field
                label={t('provider.reasoningStyle')}
                htmlFor="provider-reasoning"
                help={t('provider.reasoningStyleHint')}
                error={fields.reasoning}
              >
                <YamlEditor
                  value={reasoning}
                  onChange={setReasoning}
                  placeholder={'reasoningConfig:\n  type: enabled\n  maxReasoningEffort: "{{effort}}"'}
                />
              </Field>
            ) : null}

            {kind === 'bedrock' ? (
              <Field
                label={t('provider.cache')}
                help={t('provider.cacheHint')}
                htmlFor="provider-cache"
              >
                <Toggle checked={cache} onChange={setCache} label={t('provider.cache')} />
              </Field>
            ) : null}

            <Field
              label={kind === 'bedrock' ? t('provider.endpoint') : t('provider.baseUrl')}
              htmlFor="provider-base"
              help={kind === 'bedrock' ? t('provider.endpointHint') : t('provider.baseUrlHint')}
              error={fields.baseUrl} validation={validation.baseUrl}
            >
              <Input
                id="provider-base" required={kind !== 'bedrock'}
                value={baseUrl}
                invalid={Boolean(fields.baseUrl)}
                onChange={(event) => { setBaseUrl(event.target.value); setFields((current) => ({ ...current, baseUrl: '' })) }}
                autoComplete="off"
                spellCheck={false}
              />
            </Field>

            {kind === 'openai' ? (
              <Field
                label={t('provider.apiKey')}
                htmlFor="provider-key"
                help={!clearCredential && provider?.hasCredential ? t('provider.apiKeyStored', { hint: provider.credentialHint }) : undefined}
                hint={!clearCredential && provider && !provider.hasCredential ? t('provider.credentialMissing') : undefined}
                error={fields.apiKey} validation={validation.apiKey}
              >
                <div className="input-with-action">
                  <Input
                    id="provider-key" required={!provider}
                    type="password"
                    value={apiKey}
                    invalid={Boolean(fields.apiKey)}
                    placeholder={provider?.hasCredential ? '••••••••' : ''}
                    onChange={(event) => { setApiKey(event.target.value); setFields((current) => ({ ...current, apiKey: '' })) }}
                    autoComplete="new-password"
                    spellCheck={false}
                  />
                  {provider?.hasCredential ? (
                    <Button
                      size="sm"
                      variant="secondary"
                      type="button"
                      onClick={() => setClearCredential((value) => !value)}
                    >
                      {clearCredential ? t('common.cancel') : t('provider.clear')}
                    </Button>
                  ) : null}
                </div>
              </Field>
            ) : null}

            <div className="detail-row">
              <span>{t('providers.enabled')}</span>
              <Toggle
                checked={enabled}
                onChange={setEnabled}
                label={t('providers.enabled')}
              />
            </div>

            {provider && can('ai:providers:update') ? (
              <div className="probe-row">
                <Button
                  size="sm"
                  variant="secondary"
                  loading={testMutation.isPending}
                  onClick={() => testMutation.mutate(provider.id)}
                >
                  {testMutation.isPending ? t('provider.testing') : t('provider.testSaved')}
                </Button>
                {!testMutation.isPending && probe ? (
                  probe.ok ? (
                    <span className="probe-ok" role="status">
                      ✓ {t('provider.testOk', { ms: probe.latencyMs })}
                      {probe.reply ? ` · ${probe.reply}` : ''}
                    </span>
                  ) : (
                    <span className="probe-fail" role="alert">{probe.error || t('provider.testFailed')}</span>
                  )
                ) : null}
                {testMutation.isError ? <span className="probe-fail" role="alert">{errorText(testMutation.error)}</span> : null}
              </div>
            ) : null}
          </>
        ) : null}

        {tab === 'models' ? (
          <>
            <div className="provider-model-toolbar">
              <Input
                aria-label={t('provider.modelId')}
                value={modelDraft}
                placeholder={t('provider.modelPlaceholder')}
                onChange={(event) => setModelDraft(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    event.preventDefault()
                    addModel()
                  }
                }}
                autoComplete="off"
                spellCheck={false}
              />
              <Button size="sm" variant="secondary" icon={<PlusIcon size={13} />} onClick={addModel}
                disabled={!modelDraft.trim() || models.some((model) => model.id === modelDraft.trim())}>
                {t('provider.addModel')}
              </Button>
              {can('ai:providers:update') ? <Button
                size="sm"
                variant="secondary"
                loading={discoverMutation.isPending}
                onClick={discover}
              >
                {discoverMutation.isPending ? t('provider.discovering') : t('provider.discover')}
              </Button> : null}
            </div>
            {discoveryError ? <p className="field-error" role="alert">{discoveryError}</p> : null}
            {matchesDiscovery && discoveryCount !== undefined ? <p className="field-hint" role="status">
              {discoveryCount ? t('provider.discoverComplete', { count: discoveryCount }) : t('provider.discoverEmpty')}
            </p> : null}

            {models.length === 0 ? (
              <p className="field-hint">{t('provider.modelsEmpty')}</p>
            ) : (
              <div className="model-list">
                {models.map((model) => {
                  const takenWindows = new Set(model.contextWindows.map((item) => item.value))
                  return (
                    <div className="model-card" key={model.id}>
                      <div className="model-card-head">
                        <span className="model-card-id" title={model.id}>
                          {model.id}
                        </span>
                        {/* A cheap model that names conversations is not one somebody picks to
                            think with, so it says which of the two it is. */}
                        <Select
                          className="model-purpose"
                          value={model.purpose ?? 'chat'}
                          aria-label={`${t('provider.purpose')} ${model.id}`}
                          onChange={(event) =>
                            updateModel(model.id, { purpose: event.target.value as 'chat' | 'utility' })
                          }
                        >
                          <option value="chat">{t('provider.purposeChat')}</option>
                          <option value="utility">{t('provider.purposeUtility')}</option>
                        </Select>
                        <Toggle
                          checked={model.enabled}
                          onChange={(value) => updateModel(model.id, { enabled: value })}
                          label={model.id}
                        />
                        <button
                          type="button"
                          className="icon-btn"
                          aria-label={`${t('common.delete')} ${model.id}`}
                          onClick={() =>
                            setModels((current) => current.filter((item) => item.id !== model.id))
                          }
                        >
                          <TrashIcon size={14} />
                        </button>
                      </div>

                      <div className="model-field">
                        <span className="model-field-label">{t('provider.context')}</span>
                        <div className="chip-row">
                          {model.contextWindows.map((window) => (
                            <button
                              key={window.value}
                              type="button"
                              className="chip"
                              title={`${window.value.toLocaleString()} tokens`}
                              onClick={() =>
                                updateModel(model.id, {
                                  contextWindows: model.contextWindows.filter(
                                    (item) => item.value !== window.value,
                                  ),
                                })
                              }
                            >
                              {window.label || window.value}
                              <span className="chip-x" aria-hidden="true">×</span>
                            </button>
                          ))}
                          <select
                            className="chip chip-add"
                            value=""
                            aria-label={`${model.id} ${t('provider.addWindow')}`}
                            onChange={(event) => {
                              const picked = WINDOW_CANDIDATES.find(
                                (item) => item.value === Number(event.target.value),
                              )
                              if (!picked) return
                              updateModel(model.id, {
                                contextWindows: [...model.contextWindows, picked].sort(
                                  (a, b) => a.value - b.value,
                                ),
                              })
                            }}
                          >
                            <option value="">+</option>
                            {WINDOW_CANDIDATES.filter((item) => !takenWindows.has(item.value)).map(
                              (item) => (
                                <option key={item.value} value={item.value}>
                                  {item.label}
                                </option>
                              ),
                            )}
                          </select>
                        </div>

                      </div>

                      <div className="model-field">
                        <span className="model-field-label">{t('provider.maxOutput')}</span>
                        <Select
                          className="input-inline"
                          value={String(model.maxOutputTokens)}
                          aria-label={`${model.id} ${t('provider.maxOutput')}`}
                          onChange={(event) =>
                            updateModel(model.id, { maxOutputTokens: Number(event.target.value) })
                          }
                        >
                          <option value="0">—</option>
                          {OUTPUT_PRESETS.map((preset) => (
                            <option key={preset.value} value={preset.value}>
                              {preset.label}
                            </option>
                          ))}
                        </Select>
                      </div>

                      <div className="model-field">
                        <span className="model-field-label">{t('provider.reasoning')}</span>
                        <div className="chip-row">
                          {efforts.map((effort) => {
                            const active = model.reasoningEfforts.includes(effort.value)
                            return (
                              <button
                                key={effort.value}
                                type="button"
                                className={cn('chip', active && 'chip-on')}
                                title={t(effort.key)}
                                onClick={() =>
                                  updateModel(model.id, {
                                    reasoningEfforts: active
                                      ? model.reasoningEfforts.filter((item) => item !== effort.value)
                                      : [...model.reasoningEfforts, effort.value],
                                  })
                                }
                              >
                                {t(effort.key)}
                              </button>
                            )
                          })}
                        </div>
                      </div>

                      {/* Whether this model reads pictures is a fact about the model, and the only
                          place it can be said: a composer offering to paste an image at a model that
                          cannot see it is a message that arrives as a broken attachment. */}
                      <div className="model-field">
                        <div className="heading-with-info">
                          <span className="model-field-label">{t('provider.vision')}</span>
                          <InfoTip label={t('provider.vision')}>{t('provider.visionHint')}</InfoTip>
                        </div>
                        <Toggle
                          checked={model.vision}
                          onChange={(value) => updateModel(model.id, { vision: value })}
                          label={`${t('provider.vision')} ${model.id}`}
                        />
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </>
        ) : null}

        {error ? (
          <p className="field-error" role="alert">
            {error}
          </p>
        ) : null}
      </fieldset>
    </Modal>
    {dismissal.confirmation}
  </>)
}
