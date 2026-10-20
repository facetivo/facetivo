import { useEffect, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button, Field, Input, Modal, Select, Toggle } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { ApiError, api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type {
  DataSource,
  DataSourceProbe,
  Dialect,
  UpdateDataSourcePayload,
} from '@console/types'

export function DataSourceDialog({
  open,
  source,
  dialects,
  onClose,
  onSaved,
  onDelete,
}: {
  open: boolean
  source: DataSource | null
  dialects: Dialect[]
  onClose: () => void
  onSaved: () => void
  onDelete: (source: DataSource) => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()

  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [engine, setEngine] = useState('mysql')
  const [host, setHost] = useState('')
  const [port, setPort] = useState('')
  const [database, setDatabase] = useState('')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [clearPassword, setClearPassword] = useState(false)
  const [enabled, setEnabled] = useState(true)
  const [probe, setProbe] = useState<DataSourceProbe | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  const selected = dialects.find((item) => item.key === engine)

  useEffect(() => {
    if (!open) return
    setName(source?.name ?? '')
    setSlug(source?.slug ?? '')
    setEngine(source?.engine ?? dialects[0]?.key ?? 'mysql')
    setHost(source?.host ?? '')
    setPort(source ? String(source.port) : '')
    setDatabase(source?.database ?? '')
    setUsername(source?.username ?? '')
    setPassword('')
    setClearPassword(false)
    setEnabled(source?.enabled ?? true)
    setProbe(null)
    setFields({})
    setError('')
    setSaving(false)
  }, [open, source, dialects])

  // The port follows the engine only while it still holds one engine's default:
  // a port somebody typed is theirs, and silently rewriting it would break the
  // Doris that listens on 9031 on purpose.
  const changeEngine = (next: string) => {
    const previous = dialects.find((item) => item.key === engine)
    setEngine(next)
    const picked = dialects.find((item) => item.key === next)
    if (picked && (!port || String(previous?.defaultPort) === port)) {
      setPort(String(picked.defaultPort))
    }
  }

  // Tests what is on screen rather than what is stored, so a connection can be
  // checked before it exists. Editing with an empty password reuses the stored
  // one, because the form never echoes it back.
  const testMutation = useMutation({
    mutationFn: () =>
      api.testDataSourceDraft({
        engine,
        host: host.trim(),
        port: Number(port) || 0,
        database: database.trim(),
        username: username.trim(),
        password: password.trim() || undefined,
        dataSourceId: source?.id,
      }),
    onSuccess: setProbe,
    onError: (err) =>
      setProbe({ ok: false, latencyMs: 0, server: '', error: errorText(err) }),
  })

  const save = async () => {
    const next: Record<string, string> = {}
    if (!name.trim()) next.name = t('drawer.nameRequired')
    if (!slug.trim()) next.slug = t('drawer.nameRequired')
    if (!host.trim()) next.host = t('drawer.nameRequired')
    if (!database.trim()) next.database = t('drawer.nameRequired')
    if (!username.trim()) next.username = t('drawer.nameRequired')
    if (!source && !password.trim()) next.password = t('drawer.nameRequired')
    if (Object.keys(next).length > 0) {
      setFields(next)
      return
    }

    setFields({})
    setError('')
    setSaving(true)
    try {
      if (source) {
        const payload: UpdateDataSourcePayload = { expectedVersion: source.version }
        if (name.trim() !== source.name) payload.name = name.trim()
        if (slug.trim() !== source.slug) payload.slug = slug.trim()
        if (engine !== source.engine) payload.engine = engine
        if (host.trim() !== source.host) payload.host = host.trim()
        if ((Number(port) || 0) !== source.port) payload.port = Number(port) || 0
        if (database.trim() !== source.database) payload.database = database.trim()
        if (username.trim() !== source.username) payload.username = username.trim()
        if (enabled !== source.enabled) payload.enabled = enabled
        if (clearPassword) payload.password = ''
        else if (password.trim()) payload.password = password.trim()
        await api.updateDataSource(source.id, payload)
        push('success', t('datasources.updated'), name.trim())
      } else {
        await api.createDataSource({
          name: name.trim(),
          slug: slug.trim(),
          engine,
          host: host.trim(),
          port: Number(port) || 0,
          database: database.trim(),
          username: username.trim(),
          password: password.trim(),
          enabled,
        })
        push('success', t('datasources.created'), name.trim())
      }
      onSaved()
    } catch (err) {
      if (err instanceof ApiError) {
        setError(errorText(err))
        setFields(fieldText(err))
      } else {
        setError(t('datasources.saveFailed'))
      }
    } finally {
      setSaving(false)
    }
  }

  const canWrite = source ? can('data:datasources:update') : can('data:datasources:create')
  const passwordHint = clearPassword
    ? undefined
    : source?.hasPassword
      ? t('datasource.passwordStored', { hint: source.passwordHint })
      : source
        ? t('datasource.passwordMissing')
        : undefined

  return (
    <Modal
      open={open}
      onClose={onClose}
      size="wide"
      title={source ? source.name : t('datasources.new')}
      description={source ? source.slug : undefined}
      footer={
        <>
          {source && can('data:datasources:delete') ? (
            <Button variant="ghost" className="btn-danger-text" onClick={() => onDelete(source)}>
              {t('common.delete')}
            </Button>
          ) : (
            <span />
          )}
          <Button variant="ghost" onClick={onClose} disabled={saving}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={saving} disabled={!canWrite} onClick={save}>
            {source ? t('common.saveChanges') : t('datasource.create')}
          </Button>
        </>
      }
    >
      <div className="dialog-stack">
        <div className="form-row">
          <Field label={t('datasource.name')} htmlFor="source-name" error={fields.name}>
            <Input
              id="source-name"
              value={name}
              invalid={Boolean(fields.name)}
              onChange={(event) => setName(event.target.value)}
              autoComplete="off"
            />
          </Field>
          <Field
            label={t('datasource.slug')}
            htmlFor="source-slug"
            hint={t('datasource.slugHint')}
            error={fields.slug}
          >
            <Input
              id="source-slug"
              value={slug}
              invalid={Boolean(fields.slug)}
              onChange={(event) => setSlug(event.target.value)}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
            />
          </Field>
        </div>

        <div className="form-row">
          <Field
            label={t('datasource.engine')}
            htmlFor="source-engine"
            hint={selected ? t('datasource.engineHint', { driver: selected.driver }) : undefined}
            error={fields.engine}
          >
            <Select
              id="source-engine"
              value={engine}
              invalid={Boolean(fields.engine)}
              onChange={(event) => changeEngine(event.target.value)}
            >
              {dialects.map((item) => (
                <option key={item.key} value={item.key}>
                  {t(`dialect.${item.key}` as MessageKey)}
                </option>
              ))}
            </Select>
          </Field>
          <Field
            label={t('datasource.port')}
            htmlFor="source-port"
            hint={t('datasource.portHint')}
            error={fields.port}
          >
            <Input
              id="source-port"
              value={port}
              invalid={Boolean(fields.port)}
              inputMode="numeric"
              placeholder={selected ? String(selected.defaultPort) : ''}
              onChange={(event) => setPort(event.target.value.replace(/[^0-9]/g, ''))}
              autoComplete="off"
            />
          </Field>
        </div>

        <Field label={t('datasource.host')} htmlFor="source-host" error={fields.host}>
          <Input
            id="source-host"
            value={host}
            invalid={Boolean(fields.host)}
            placeholder="starrocks-fe.internal"
            onChange={(event) => setHost(event.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
        </Field>

        <div className="form-row">
          <Field
            label={t('datasource.database')}
            htmlFor="source-database"
            error={fields.database}
          >
            <Input
              id="source-database"
              value={database}
              invalid={Boolean(fields.database)}
              onChange={(event) => setDatabase(event.target.value)}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
          <Field label={t('datasource.username')} htmlFor="source-user" error={fields.username}>
            <Input
              id="source-user"
              value={username}
              invalid={Boolean(fields.username)}
              onChange={(event) => setUsername(event.target.value)}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
        </div>

        <Field
          label={t('datasource.password')}
          htmlFor="source-password"
          hint={passwordHint}
          error={fields.password}
        >
          <div className="input-with-action">
            <Input
              id="source-password"
              type="password"
              value={password}
              invalid={Boolean(fields.password)}
              placeholder={source?.hasPassword ? '••••••••' : ''}
              onChange={(event) => setPassword(event.target.value)}
              autoComplete="new-password"
              spellCheck={false}
            />
            {source?.hasPassword ? (
              <Button
                size="sm"
                variant="secondary"
                type="button"
                onClick={() => setClearPassword((value) => !value)}
              >
                {clearPassword ? t('common.cancel') : t('provider.clear')}
              </Button>
            ) : null}
          </div>
        </Field>

        <div className="detail-row">
          <span>{t('datasources.enabled')}</span>
          <Toggle
            checked={enabled}
            onChange={setEnabled}
            label={t('datasources.enabled')}
          />
        </div>

        <div className="probe-row">
          <Button
            size="sm"
            variant="secondary"
            loading={testMutation.isPending}
            disabled={!can('data:datasources:test')}
            onClick={() => testMutation.mutate()}
          >
            {testMutation.isPending ? t('datasource.testing') : t('datasource.test')}
          </Button>
          {probe ? (
            probe.ok ? (
              <span className="probe-ok">
                ✓ {t('datasource.testOk', { ms: probe.latencyMs })}
                {probe.server ? ` · ${probe.server}` : ''}
              </span>
            ) : (
              <span className="probe-fail">{probe.error}</span>
            )
          ) : null}
        </div>

        {error ? (
          <p className="field-error" role="alert">
            {error}
          </p>
        ) : null}
      </div>
    </Modal>
  )
}
