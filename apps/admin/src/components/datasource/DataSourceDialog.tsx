import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, DeleteTrigger, Field, IconButton, Input, Modal, Select, Tabs, Toggle } from '@console/components/ui'
import { CloseIcon, PulseIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { ApiError, adminApi as api } from '@console/lib/api'
import { resourceSlug } from '@console/lib/validation'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type {
  DataSource,
  DatasourceGrant,
  Dialect,
  TestDataSourcePayload,
  UpdateDataSourcePayload,
} from '@console/types'
import { DataSourceProbeResult } from './DataSourceProbeResult'
import { DatasetDomainPrincipalPicker, principalKey } from '../../pages/datasets/DatasetDomainPrincipalPicker'
import { AdminLoadError, AdminLoading } from '../AdminQueryFeedback'
import { useDraftDismissal } from '../useDraftDismissal'

export function DataSourceDialog({
  source,
  dialects,
  onClose,
  onSaved,
  onDelete,
}: {
  source: DataSource | null
  dialects: Dialect[]
  onClose: () => void
  onSaved: () => void
  onDelete: (source: DataSource) => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [name, setName] = useState(source?.name ?? '')
  const [slug, setSlug] = useState(source?.slug ?? '')
  const [chosenEngine, setEngine] = useState(source?.engine)
  const [host, setHost] = useState(source?.host ?? '')
  const [port, setPort] = useState(source ? String(source.port) : '')
  const [database, setDatabase] = useState(source?.database ?? '')
  const [catalog, setCatalog] = useState(source?.catalog ?? '')
  const [username, setUsername] = useState(source?.username ?? '')
  const [password, setPassword] = useState('')
  const [clearPassword, setClearPassword] = useState(false)
  const [enabled, setEnabled] = useState(source?.enabled ?? true)
  // Who may query: the switch, and the list that only means anything when it is on.
  // Two questions, two tabs: where the connection points, and who may query through it. They
  // are answered at different times by different people, and one column of both is a form
  // nobody reads to the end.
  const [tab, setTab] = useState<'connection' | 'access'>('connection')
  const [restricted, setRestricted] = useState(source?.restricted ?? false)
  const [grantEdits, setGrantEdits] = useState<DatasourceGrant[]>()
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  const engine = chosenEngine ?? dialects[0]?.key ?? 'mysql'
  const selected = dialects.find((item) => item.key === engine)

  // The port follows the engine only while it still holds one engine's default:
  // a port somebody typed is theirs, and silently rewriting it would break the
  // StarRocks instance that listens on 9031 on purpose.
  const changeEngine = (next: string) => {
    const previous = dialects.find((item) => item.key === engine)
    setEngine(next)
    const picked = dialects.find((item) => item.key === next)
    if (picked && (!port || String(previous?.defaultPort) === port)) {
      setPort(String(picked.defaultPort))
    }
  }

  const testInput: TestDataSourcePayload = {
    engine,
    host: host.trim(),
    port: Number(port) || 0,
    database: database.trim(),
    catalog: catalog.trim(),
    username: username.trim(),
    params: source?.params,
    password: clearPassword ? undefined : password.trim() || undefined,
    dataSourceId: clearPassword ? undefined : source?.id,
  }
  const testMutation = useMutation({ mutationFn: api.testDataSourceDraft })
  // A completed probe describes the submitted connection settings.
  const matchesProbe = JSON.stringify(testMutation.variables) === JSON.stringify(testInput)

  // Who may query it, read only while the switch is on: an editor nobody opened is a request
  // nobody needed.
  const grantQuery = useQuery({
    queryKey: ['datasource-grants', source?.id],
    queryFn: () => api.dataSourceGrants(source!.id),
    enabled: Boolean(source) && restricted,
  })
  const grants = grantEdits ?? grantQuery.data?.grants ?? []
  const granted = new Set(grants.map(principalKey))
  const grantsChanged = Boolean(grantEdits && grantQuery.data && (grantEdits.length !== grantQuery.data.grants.length ||
    grantQuery.data.grants.some((grant) => !granted.has(principalKey(grant)))))
  const dirty = name !== (source?.name ?? '') || slug !== (source?.slug ?? '') ||
    engine !== (source?.engine ?? dialects[0]?.key ?? 'mysql') || host !== (source?.host ?? '') ||
    port !== (source ? String(source.port) : '') || database !== (source?.database ?? '') || catalog !== (source?.catalog ?? '') ||
    username !== (source?.username ?? '') || Boolean(password) || clearPassword || enabled !== (source?.enabled ?? true) ||
    restricted !== (source?.restricted ?? false) || grantsChanged
  const dismissal = useDraftDismissal(dirty, saving, onClose)
  const addGrant = (grant: DatasourceGrant) => {
    if (!granted.has(principalKey(grant))) setGrantEdits([...grants, grant])
  }
  const removeGrant = (drop: DatasourceGrant) => {
    setGrantEdits(grants.filter((grant) => principalKey(grant) !== principalKey(drop)))
  }

  const validation = {
    name: !name.trim() ? t('validation.required') : Array.from(name.trim()).length > 80 ? t('validation.maxLength', { count: 80 }) : undefined,
    slug: !resourceSlug.test(slug.trim()) ? t(slug.trim() ? 'validation.slug' : 'validation.required') : undefined,
    host: !host.trim() ? t('validation.required') : /[ \t/]|^http/.test(host.trim()) ? t('validation.host') : undefined,
    port: port.trim() && (!/^\d+$/.test(port.trim()) || Number(port) > 65535) ? t('validation.port') : undefined,
    database: selected?.requiresDatabase && !database.trim() ? t('validation.required') : undefined,
    username: !username.trim() ? t('validation.required') : undefined,
    password: !source && !password.trim() ? t('validation.required') : undefined,
  }

  const save = async () => {
    const next = Object.fromEntries(Object.entries(validation).filter((entry): entry is [string, string] => Boolean(entry[1])))
    if (Object.keys(next).length > 0) {
      setFields(next)
      // The fields that are wrong are on the other tab: say so where they are.
      setTab('connection')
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
        if (catalog.trim() !== source.catalog) payload.catalog = catalog.trim()
        if (username.trim() !== source.username) payload.username = username.trim()
        if (enabled !== source.enabled) payload.enabled = enabled
        if (restricted !== source.restricted) payload.restricted = restricted
        if (clearPassword) payload.password = ''
        else if (password.trim()) payload.password = password.trim()
        await api.updateDataSource(source.id, payload)
        // After the connection, and only if the list changed: a failed patch must not leave a
        // grant list behind that belongs to a switch nobody turned on.
        if (grantsChanged) {
          await api.setDataSourceGrants(source.id, grants)
          // The list was read when this dialog opened, and this dialog does not unmount when it
          // closes — without this, reopening it shows what was there before the save.
          await queryClient.invalidateQueries({
            queryKey: ['datasource-grants', source.id],
          })
        }
        push('success', t('datasources.updated'), name.trim())
      } else {
        await api.createDataSource({
          name: name.trim(),
          slug: slug.trim(),
          engine,
          host: host.trim(),
          port: Number(port) || 0,
          database: database.trim(),
          catalog: catalog.trim(),
          username: username.trim(),
          password: password.trim(),
          enabled,
          restricted,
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
  return (<>
    <Modal
      open
      busy={saving}
      onClose={dismissal.requestClose}
      size="lg"
      title={source ? source.name : t('datasources.new')}
      description={source ? source.slug : undefined}
      footer={
        <>
          {source && can('data:datasources:delete') ? (
            <DeleteTrigger disabled={saving} onClick={() => onDelete(source)} />
          ) : null}
          <Button variant="ghost" onClick={dismissal.requestClose} disabled={saving}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={saving} disabled={!canWrite} onClick={save}>
            {t(source ? 'common.save' : 'common.create')}
          </Button>
        </>
      }
    >
      <div className="dialog-stack admin-connection-fields">
        <div className="connection-nav">
          <Tabs
            value={tab}
            onChange={setTab}
            label={t('datasource.tabs')}
            items={[
              { value: 'connection', label: t('datasource.tabConnection') },
              { value: 'access', label: t('datasource.tabAccess') },
            ]}
          />
          {tab === 'connection' ? (
            <IconButton type="button" label={t(testMutation.isPending ? 'datasource.testing' : 'datasource.test')}
              loading={testMutation.isPending} disabled={saving || !can('data:datasources:test')}
              onClick={() => testMutation.mutate(testInput)}>
              <PulseIcon size={16} />
            </IconButton>
          ) : null}
        </div>
        {tab === 'connection' && matchesProbe && !testMutation.isPending ? <DataSourceProbeResult probe={testMutation.data}
          error={testMutation.isError ? errorText(testMutation.error) : undefined} /> : null}

        {tab === 'connection' ? (
          <>
        <div className="form-row">
          <Field label={t('datasource.name')} htmlFor="source-name" error={fields.name} validation={validation.name}>
            <Input
              id="source-name" required
              value={name}
              invalid={Boolean(fields.name)}
              onChange={(event) => { setName(event.target.value); setFields((current) => ({ ...current, name: '' })) }}
              autoComplete="off"
            />
          </Field>
          <Field
            label={t('datasource.slug')}
            htmlFor="source-slug"
            help={t('datasource.slugHint')}
            error={fields.slug} validation={validation.slug}
          >
            <Input
              id="source-slug" required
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
          <Field
            label={t('datasource.engine')}
            htmlFor="source-engine"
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
          <Field label={t('datasource.port')} htmlFor="source-port" error={fields.port} validation={validation.port}>
            <Input
              id="source-port"
              value={port}
              invalid={Boolean(fields.port)}
              inputMode="numeric"
              placeholder={selected ? String(selected.defaultPort) : ''}
              onChange={(event) => { setPort(event.target.value); setFields((current) => ({ ...current, port: '' })) }}
              autoComplete="off"
            />
          </Field>
        </div>

        <div className="form-row">
          <Field label={t('datasource.host')} htmlFor="source-host" error={fields.host} validation={validation.host}>
            <Input
              id="source-host" required
              value={host}
              invalid={Boolean(fields.host)}
              placeholder="starrocks-fe.internal"
              onChange={(event) => { setHost(event.target.value); setFields((current) => ({ ...current, host: '' })) }}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
          {selected?.supportsCatalog ? <Field
            label={t('datasource.catalog')}
            htmlFor="source-catalog"
            help={t('datasource.catalogHint')}
            error={fields.catalog}
          >
            <Input
              id="source-catalog"
              value={catalog}
              invalid={Boolean(fields.catalog)}
              placeholder="catalog_name"
              onChange={(event) => setCatalog(event.target.value)}
              autoComplete="off"
              spellCheck={false}
            />
          </Field> : null}
          <Field
            label={t('datasource.database')}
            htmlFor="source-database"
            help={
              selected && !selected.requiresDatabase
                ? t('datasource.databaseOptional')
                : undefined
            }
            error={fields.database} validation={validation.database}
          >
            <Input
              id="source-database" required={selected?.requiresDatabase}
              value={database}
              invalid={Boolean(fields.database)}
              onChange={(event) => { setDatabase(event.target.value); setFields((current) => ({ ...current, database: '' })) }}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
        </div>

        <div className="form-row">
          <Field label={t('datasource.username')} htmlFor="source-user" error={fields.username} validation={validation.username}>
            <Input
              id="source-user" required
              value={username}
              invalid={Boolean(fields.username)}
              onChange={(event) => { setUsername(event.target.value); setFields((current) => ({ ...current, username: '' })) }}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
          <Field
            label={t('datasource.password')}
            htmlFor="source-password"
            help={!clearPassword && source?.hasPassword ? t('datasource.passwordStored', { hint: source.passwordHint }) : undefined}
            hint={!clearPassword && source && !source.hasPassword ? t('datasource.passwordMissing') : undefined}
            error={fields.password} validation={validation.password}
          >
            <div className="input-with-action">
              <Input
                id="source-password" required={!source}
                type="password"
                value={password}
                invalid={Boolean(fields.password)}
                placeholder={source?.hasPassword ? '••••••••' : ''}
                onChange={(event) => { setPassword(event.target.value); setFields((current) => ({ ...current, password: '' })) }}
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
        </div>
          </>
        ) : (
          <>
        <div className="detail-row">
          <span>{t('datasources.enabled')}</span>
          <Toggle
            checked={enabled}
            onChange={setEnabled}
            label={t('datasources.enabled')}
          />
        </div>

        {/* The switch, and — once the connection exists — the names that give it meaning. One
            line and one wrapped list, with no frame of their own: a dialog is already a frame. */}
        <div className="detail-row">
          <span>{t('datasource.restricted')}</span>
          <Toggle
            checked={restricted}
            onChange={setRestricted}
            label={t('datasource.restricted')}
          />
        </div>

        {restricted ? (
          <div className="detail-body">
            {source && grantQuery.isPending ? <AdminLoading /> : source && grantQuery.isError && !grantQuery.data ? (
              <AdminLoadError error={grantQuery.error} retrying={grantQuery.isFetching} retry={() => void grantQuery.refetch()} />
            ) : source ? (
              <DatasetDomainPrincipalPicker chosen={granted}
                disabled={!can('data:datasources:update')} onSelect={addGrant}>
                {grants.length ? <ul className="grant-list domain-access-grants">
                  {grants.map((grant) => (
                    <li key={`${grant.principalType}:${grant.principalId}`} className="grant-chip">
                      <span className="grant-kind">
                        {grant.principalType === 'group'
                          ? t('datasource.grantsGroups')
                          : t('datasource.grantsPeople')}
                      </span>
                      <span className="grant-name">{grant.name || grant.principalId}</span>
                      <IconButton type="button" className="grant-remove"
                        label={t('datasource.grantRemove', {
                          name: grant.name || grant.principalId,
                        })}
                        disabled={!can('data:datasources:update')}
                        onClick={() => removeGrant(grant)}
                      >
                        <CloseIcon size={12} />
                      </IconButton>
                    </li>
                  ))}
                </ul> : <p className="grant-note">{t('datasource.restrictedHint')}</p>}
              </DatasetDomainPrincipalPicker>
            ) : (
              <p className="grant-note">{t('datasource.restrictedHint')} {t('datasource.grantsAfterSave')}</p>
            )}
          </div>
        ) : null}

          </>
        )}

        {error ? (
          <p className="field-error" role="alert">
            {error}
          </p>
        ) : null}
      </div>
    </Modal>
    {dismissal.confirmation}
  </>)
}
