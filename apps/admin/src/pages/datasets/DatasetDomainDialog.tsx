import { useId, useLayoutEffect, useRef, useState } from 'react'
import { DatasetDomainShardRouting } from '@console/components/dataset/domains/DatasetDomainShardRouting'
import { Button, DeleteTrigger, Field, Input, Modal, Select, Tabs, Textarea } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { DataSource, DatasetDomain, DatasetDomainKind, DatasetDomainSharding } from '@console/types'
import { useDraftDismissal } from '../../components/useDraftDismissal'

type DomainTab = 'general' | 'tables' | 'routing'

export function DatasetDomainDialog({ domain, sources, onClose, onSaved }: {
  domain?: DatasetDomain
  sources: DataSource[]
  onClose: () => void
  onSaved: (id: string | undefined) => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const id = useId()
  const form = useRef<HTMLDivElement>(null)
  const focusError = useRef(false)
  const [name, setName] = useState(domain?.name ?? '')
  const [description, setDescription] = useState(domain?.description ?? '')
  const [source, setSource] = useState(domain?.dataSourceId ?? '')
  const [kind, setKind] = useState<DatasetDomainKind>(domain?.kind ?? 'single')
  const sharded = kind === 'sharded'
  const [tab, setTab] = useState<DomainTab>('general')
  const [draft, setDraft] = useState<DatasetDomainSharding>(domain?.sharding ?? { keys: [] })
  const [keyText, setKeyText] = useState(domain?.sharding?.keys.join(', ') ?? '')
  const [initialSources] = useState(() => [...new Set(Object.values(domain?.sharding?.tables ?? {})
    .flatMap(tables => tables.map(table => table.dataSourceId)))])
  const [sourceIds, setSourceIds] = useState(initialSources)
  const sharding = { ...draft, keys: keyText.split(/[,，]/).map(key => key.trim()).filter(Boolean) }
  const used = new Set(Object.values(sharding.tables ?? {}).flatMap(tables => tables.map(table => table.dataSourceId)))
  const [busy, setBusy] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const dirty = name !== (domain?.name ?? '') || description !== (domain?.description ?? '') ||
    source !== (domain?.dataSourceId ?? '') || kind !== (domain?.kind ?? 'single') ||
    keyText !== (domain?.sharding?.keys.join(', ') ?? '') ||
    JSON.stringify(draft) !== JSON.stringify(domain?.sharding ?? { keys: [] }) ||
    sourceIds.length !== initialSources.length || sourceIds.some((one) => !initialSources.includes(one))
  const dismissal = useDraftDismissal(dirty, busy, onClose)

  useLayoutEffect(() => {
    if (!focusError.current || busy || !form.current) return
    focusError.current = false
    const invalid = [...form.current.querySelectorAll<HTMLElement>('[aria-invalid="true"]')]
      .find((control) => !control.closest('[hidden]'))
    const panel = document.getElementById(`${id}-panel-${tab}`)
    const alert = invalid ?? panel?.querySelector<HTMLElement>('[role="alert"]')
    if (!invalid && alert) alert.tabIndex = -1
    alert?.focus()
  }, [busy, fields, id, tab])

  const clearField = (field: string) => {
    setFields(current => {
      if (!current[field]) return current
      const next = { ...current }
      delete next[field]
      return next
    })
  }

  const showErrors = (problems: Record<string, string>) => {
    focusError.current = true
    setFields(problems)
    if (['name', 'description', 'kind', 'sharding', 'dataSourceId', 'shardKeys'].some(key => problems[key])) {
      setTab('general')
    } else if (problems['shardRoute.tables']) {
      setTab('tables')
    } else if (problems['shardRoute.script']) {
      setTab('routing')
    }
  }

  const save = async () => {
    if (busy) return
    const invalid: Record<string, string> = {}
    if (!name.trim()) invalid.name = t('validation.required')
    if (!sharded && !source) invalid.dataSourceId = t('validation.required')
    if (sharded && !sharding.keys.length) invalid.shardKeys = t('datasets.shardKeysMissing')
    if (sharded && !sourceIds.length) invalid['shardRoute.tables'] = t('datasets.shardSourcesMissing')
    else if (sharded && sourceIds.some(id => !used.has(id))) invalid['shardRoute.tables'] = t('datasets.shardSourceTablesMissing')
    if (Object.keys(invalid).length) {
      showErrors(invalid)
      setError('')
      return
    }
    setBusy(true)
    setError('')
    setFields({})
    try {
      const input = { name, description, kind, dataSourceId: sharded ? undefined : source, sharding: sharded ? sharding : null }
      const result = domain
        ? await api.updateDatasetDomain(domain.id, { ...input, expectedVersion: domain.version! })
        : await api.createDatasetDomain(input)
      onSaved(result.domain.id)
    } catch (err) {
      const problems = fieldText(err)
      if (['name', 'description', 'kind', 'sharding', 'dataSourceId', 'shardKeys', 'shardRoute.tables', 'shardRoute.script'].some(key => problems[key])) {
        showErrors(problems)
      } else {
        setError(errorText(err))
      }
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    if (!domain || busy) return
    setBusy(true)
    setDeleteError('')
    try {
      await api.deleteDatasetDomain(domain.id, domain.version!)
      onSaved(undefined)
    } catch (err) {
      setDeleteError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  const cancelDelete = () => {
    setConfirming(false)
    setDeleteError('')
  }

  return <><Modal open busy={busy} size="lg" title={t(domain ? 'datasets.domainEdit' : 'datasets.domainNew')} onClose={dismissal.requestClose}
    footer={<>
      {domain?.datasetCount === 0 && can('data:datasets:delete') ? <DeleteTrigger disabled={busy} onClick={() => setConfirming(true)} /> : null}
      <Button variant="ghost" disabled={busy} onClick={dismissal.requestClose}>{t('common.cancel')}</Button>
      <Button variant="primary" loading={busy && !confirming} onClick={() => void save()}>
        {t(domain ? 'common.save' : 'common.create')}
      </Button>
    </>}>
    <div ref={form} className="dataset-domain-form" data-sharded={sharded || undefined}>
      {sharded ? <Tabs id={id} className="dataset-domain-form__tabs" label={t('datasets.domainEdit')} value={tab} onChange={setTab} items={[
        { value: 'general', label: t('datasets.domainTabGeneral') },
        { value: 'tables', label: t('datasets.domainTabTables') },
        { value: 'routing', label: t('datasets.domainTabRouting') },
      ]} /> : null}
      <div className="form-stack" hidden={sharded && tab !== 'general'} id={`${id}-panel-general`}
        role={sharded ? 'tabpanel' : undefined} aria-labelledby={sharded ? `${id}-tab-general` : undefined}>
        <div className="form-row">
          <Field label={t('datasets.name')} htmlFor="dataset-domain-name" error={fields.name}>
            <Input id="dataset-domain-name" name="name" required value={name} maxLength={100} autoComplete="off"
              onChange={(event) => { setName(event.target.value); clearField('name') }} />
          </Field>
          <Field label={t('datasets.domainKind')} htmlFor="dataset-domain-kind" error={fields.kind || fields.sharding}
            hint={sharded ? t('datasets.shardDomainQueryHint') : undefined}>
            <Select id="dataset-domain-kind" value={kind} disabled={busy}
              onChange={event => {
                setKind(event.target.value === 'sharded' ? 'sharded' : 'single')
                clearField('kind')
                clearField('sharding')
                clearField('dataSourceId')
              }}>
              <option value="single">{t('datasets.domainKindSingle')}</option>
              <option value="sharded">{t('datasets.domainKindSharded')}</option>
            </Select>
          </Field>
        </div>
        <Field label={t('datasets.description')} htmlFor="dataset-domain-description" error={fields.description}>
          <Textarea id="dataset-domain-description" name="description" rows={2} value={description} maxLength={2000}
            onChange={(event) => { setDescription(event.target.value); clearField('description') }} />
        </Field>
        {!sharded ? <Field label={t('datasets.dataSource')} htmlFor="dataset-domain-source" error={fields.dataSourceId}>
          <Select id="dataset-domain-source" name="dataSourceId" required value={source} disabled={busy}
            onChange={(event) => { setSource(event.target.value); clearField('dataSourceId') }}>
            <option value="">{t('datasets.dataSource')}</option>
            {sources.map((one) => <option value={one.id} key={one.id}>{resourceLabel(one)}</option>)}
          </Select>
        </Field> : fields.dataSourceId ? <p className="field-error" role="alert">{fields.dataSourceId}</p> : null}
        {sharded ? <Field label={t('datasets.shardKeys')} htmlFor="dataset-domain-shard-keys" error={fields.shardKeys} help={t('datasets.shardKeysHelp')}>
          <Input id="dataset-domain-shard-keys" value={keyText} disabled={busy} spellCheck={false} invalid={Boolean(fields.shardKeys)}
            placeholder="tenant_id, order_month" onChange={event => { setKeyText(event.target.value); clearField('shardKeys') }} />
        </Field> : null}
        {sharded && domain && domain.datasetCount > 0 && domain.kind === 'single'
          ? <p className="field-hint">{t('datasets.shardExistingDomain')}</p> : null}
      </div>
      {sharded ? <DatasetDomainShardRouting tab={tab} panelId={id} sources={sources} sharding={sharding} sourceIds={sourceIds}
        errors={fields} disabled={busy} canBrowse={can('data:datasources:update')}
        onChange={next => {
          if (next.tables !== draft.tables) clearField('shardRoute.tables')
          if (next.script !== draft.script) clearField('shardRoute.script')
          setDraft(next)
        }}
        onSourceIdsChange={next => { clearField('shardRoute.tables'); setSourceIds(next) }} /> : null}
    </div>
    {error ? <p className="field-error" role="alert">{error}</p> : null}
  </Modal>
  <Modal open={confirming} busy={busy} size="sm" title={t('datasets.domainDelete')} description={domain?.name}
    onClose={cancelDelete} footer={<>
      <Button variant="ghost" disabled={busy} onClick={cancelDelete}>{t('common.cancel')}</Button>
      <Button variant="danger" loading={busy} onClick={() => void remove()}>{t('common.delete')}</Button>
    </>}>
    {deleteError ? <p className="field-error" role="alert">{deleteError}</p> : null}
  </Modal>{dismissal.confirmation}</>
}
