import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, IconButton, InfoTip, Input, Select, Spinner, Textarea } from '@console/components/ui'
import { PlusIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { utf8Length } from '@console/lib/validation'
import type { PrometheusConnectionRef, PrometheusMetricPattern, PrometheusWorkspacePatterns } from '@console/types'
import { ConfigurationDrawer, ConfigurationModal } from '../../components/ConfigurationDrawer'
import { PrometheusMetricPager, usePrometheusMetricPages } from '../../components/PrometheusMetricPages'
import './metric-patterns.css'

const maxPatterns = 16
export const metricPatternsKey = (group: string) => ['prometheus', 'patterns', group]

export function MetricPatterns({ group }: { group: string }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  return <section className="wb-settings-section wb-group-data">
    <div className="heading-with-info">
      <h2 className="wb-settings-title">{t('prometheus.patterns')}</h2>
      <InfoTip label={t('prometheus.patterns')}>{t('prometheus.patternsHelp')}</InfoTip>
    </div>
    <div className="wb-settings-actions">
      <Button size="sm" onClick={() => setOpen(true)}>{t('prometheus.configurePatterns')}</Button>
    </div>
    {open ? <MetricPatternsDialog group={group} close={() => setOpen(false)} /> : null}
  </section>
}

function MetricPatternsDialog({ group, close }: { group: string; close: () => void }) {
  const { t, errorText } = useI18n()
  const settings = useQuery({ queryKey: metricPatternsKey(group), queryFn: () => api.prometheus.patterns(group), staleTime: 0 })
  const connections = useQuery({ queryKey: ['prometheus', 'workspace-connections', group], queryFn: () => api.prometheus.connections(group) })
  if (settings.data && connections.data) return <MetricPatternsForm group={group} initial={settings.data.settings}
    connections={connections.data.items} close={close} />
  const error = settings.error ?? connections.error
  return <ConfigurationDrawer title={t('prometheus.patterns')} onClose={close}>
    {error ? <p className="field-error" role="alert">{errorText(error)}</p> : <Spinner />}
  </ConfigurationDrawer>
}

function MetricPatternsForm({ group, initial, connections, close }: {
  group: string; initial: PrometheusWorkspacePatterns; connections: PrometheusConnectionRef[]; close: () => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const cache = useQueryClient()
  const [draft, setDraft] = useState(initial)
  const [editing, setEditing] = useState<PrometheusMetricPattern | null>(null)
  const save = useMutation({
    mutationFn: () => api.prometheus.savePatterns(group, draft),
    onSuccess: ({ settings }) => {
      cache.setQueryData(metricPatternsKey(group), { settings })
      close()
    },
  })
  const dirty = JSON.stringify(initial) !== JSON.stringify(draft)
  const fieldErrors = fieldText(save.error)
  const editPattern = (item: PrometheusMetricPattern) => {
    setDraft((draft) => ({
      ...draft, patterns: draft.patterns.some((row) => row.id === item.id)
        ? draft.patterns.map((row) => row.id === item.id ? item : row) : [...draft.patterns, item],
    }))
    setEditing(null)
  }
  return <ConfigurationDrawer title={t('prometheus.patterns')} dirty={dirty} busy={save.isPending}
    onClose={close} onSave={() => save.mutate()} canSave={dirty}>
    <Field label={t('prometheus.discovery')}>
      <Select value={draft.limited ? 'limited' : 'all'} onChange={(e) => setDraft({ ...draft, limited: e.target.value === 'limited' })}>
        <option value="all">{t('prometheus.discoverAll')}</option>
        <option value="limited">{t('prometheus.discoverSelected')}</option>
      </Select>
    </Field>
    <div className="wb-metric-pattern-head">
      <h3>{t('prometheus.patterns')}</h3>
      <IconButton type="button" label={t('prometheus.addPattern')}
        disabled={!connections.length || draft.patterns.length >= maxPatterns}
        onClick={() => setEditing({ id: crypto.randomUUID(), name: '', pattern: '', guidance: '',
          connectionId: connections[0].id, default: true })}>
        <PlusIcon size={15} />
      </IconButton>
    </div>
    {draft.patterns.length ? <ul className="wb-metric-pattern-list">
      {draft.patterns.map((item, index) => <li key={item.id}>
        <div className="wb-metric-pattern-row">
          {draft.limited ? <input type="checkbox" checked={item.default} aria-label={t('prometheus.includePattern', { name: item.name })}
            onChange={(e) => {
              const checked = e.target.checked
              setDraft({ ...draft, patterns: draft.patterns.map((one) => one.id === item.id ? { ...one, default: checked } : one) })
            }} /> : null}
          <button type="button" onClick={() => setEditing(item)} className="wb-metric-pattern-name" title={item.name}>{item.name}</button>
          <IconButton type="button" label={t('prometheus.removePattern', { name: item.name })}
            onClick={() => setDraft({ ...draft, patterns: draft.patterns.filter((one) => one.id !== item.id) })}><TrashIcon size={14} /></IconButton>
        </div>
        {Object.entries(fieldErrors).filter(([key]) => key.startsWith(`patterns.${index}.`)).map(([key, message]) =>
          <p key={key} className="field-error" role="alert">{message}</p>)}
      </li>)}
    </ul> : <p className="wb-settings-note">{t(connections.length ? 'prometheus.noPatterns' : 'prometheus.noConnections')}</p>}
    {save.error ? <p className="field-error" role="alert">{fieldErrors.patterns ?? errorText(save.error)}</p> : null}
    {editing ? <MetricPatternForm key={editing.id} group={group} initial={editing} connections={connections}
      existing={draft.patterns.some((item) => item.id === editing.id)} close={() => setEditing(null)} apply={editPattern} /> : null}
  </ConfigurationDrawer>
}

function MetricPatternForm({ group, initial, connections, existing, close, apply }: {
  group: string; initial: PrometheusMetricPattern; connections: PrometheusConnectionRef[]; existing: boolean
  close: () => void; apply: (item: PrometheusMetricPattern) => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const [item, setItem] = useState(initial)
  const [requested, setRequested] = useState<{ connection: string; pattern: string }>()
  const previewList = useRef<HTMLUListElement>(null)
  const available = connections.some((connection) => connection.id === item.connectionId)
  const pattern = item.pattern.trim()
  const patternIssue = utf8Length(pattern) > 160 ? t('validation.maxBytes', { count: 160 }) : undefined
  const current = available && requested?.connection === item.connectionId && requested.pattern === pattern
  const preview = usePrometheusMetricPages({ connection: item.connectionId, group, pattern, enabled: current })
  const previewPatternError = current ? fieldText(preview.error).pattern : undefined
  useEffect(() => { if (previewList.current) previewList.current.scrollTop = 0 }, [preview.page, item.connectionId, pattern])
  const valid = !previewPatternError && (available || existing && initial.connectionId === item.connectionId)
  return <ConfigurationModal title={t(existing ? 'prometheus.editPattern' : 'prometheus.addPattern')}
    onClose={close} canSave={valid} onSave={() => apply(item)} saveLabel={t('dashboards.apply')}
    secondaryAction={<Button type="button" size="sm" disabled={!available || !pattern || Boolean(patternIssue || previewPatternError)}
      loading={current && preview.isFetching && !preview.isFetchingNextPage} onClick={() => {
        if (current) preview.restart()
        else setRequested({ connection: item.connectionId, pattern })
      }}>{t('prometheus.preview')}</Button>}>
    <Field label={t('prometheus.name')} validation={utf8Length(item.name.trim()) > 120 ? t('validation.maxBytes', { count: 120 }) : undefined}>
      <Input value={item.name} required
      onChange={(e) => setItem({ ...item, name: e.target.value })} /></Field>
    <Field label={t('prometheus.connection')}><Select value={item.connectionId} required
      onChange={(e) => { setRequested(undefined); setItem({ ...item, connectionId: e.target.value }) }}>
      {!available ? <option value={item.connectionId}>{t('prometheus.panelUnavailable')}</option> : null}
      {connections.map((connection) => <option key={connection.id} value={connection.id}>{connection.name}</option>)}
    </Select></Field>
    <Field label={t('prometheus.pattern')} help={t('prometheus.patternHelp')}
      validation={patternIssue} error={previewPatternError}>
      <Input value={item.pattern} placeholder="http_request_.*|rpc_server_.*" required spellCheck={false}
        onChange={(e) => { setRequested(undefined); setItem({ ...item, pattern: e.target.value }) }} />
    </Field>
    <Field label={t('prometheus.patternGuidance')} help={t('prometheus.patternGuidanceHelp')}
      validation={utf8Length(item.guidance?.trim() ?? '') > 600 ? t('validation.maxBytes', { count: 600 }) : undefined}>
      <Textarea value={item.guidance ?? ''} rows={3} onChange={(e) => setItem({ ...item, guidance: e.target.value })} />
    </Field>
    {current && preview.isError && !previewPatternError ? <p className="field-error" role="alert">{errorText(preview.error)}</p> : null}
    {current && preview.names ? <div>
      {preview.names.length ? <ul className="wb-metric-pattern-preview" ref={previewList}>
        {preview.names.map((name) => <li key={name}><code title={name}>{name}</code></li>)}
      </ul> : <p className="wb-settings-note">{t('prometheus.noMetricMatches')}</p>}
      <PrometheusMetricPager metrics={preview} />
    </div> : null}
  </ConfigurationModal>
}
