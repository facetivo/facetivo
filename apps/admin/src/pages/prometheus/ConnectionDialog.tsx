import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { PulseIcon } from '@console/components/icons'
import { Button, Field, IconButton, Input, Modal, Select, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import { httpURL, utf8Length } from '@console/lib/validation'
import { useAuth } from '@console/state/auth'
import type { PrometheusAuthMode, PrometheusConnection, PrometheusConnectionInput } from '@console/types'
import { useDraftDismissal } from '../../components/useDraftDismissal'
import { principalKey } from '../datasets/DatasetDomainPrincipalPicker'

import { ConnectionAccess } from './ConnectionAccess'

const awsIdentifier = /^[a-z][a-z0-9-]{0,62}$/
const authModes = ['none', 'basic', 'bearer', 'sigv4'] as const

export function ConnectionDialog({ source, close, saved, initialTab = 'connection' }: {
  source: PrometheusConnection | null; initialTab?: 'connection' | 'access'; close: () => void; saved: () => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const [tab, setTab] = useState<'connection' | 'access'>(initialTab)
  const [attempt, setAttempt] = useState<'save' | 'test'>()
  const [allowPersonal, setAllowPersonal] = useState(source?.allowPersonal ?? false)
  const [restricted, setRestricted] = useState(source?.restricted ?? false)
  const [grants, setGrants] = useState(source?.grants ?? [])
  const [name, setName] = useState(source?.name ?? '')
  const [baseUrl, setBaseURL] = useState(source?.baseUrl ?? '')
  const [mode, setMode] = useState<PrometheusAuthMode>(source?.auth.mode ?? 'none')
  const [username, setUsername] = useState(source?.auth.username ?? '')
  const [region, setRegion] = useState(source?.auth.region ?? '')
  const [service, setService] = useState(source?.auth.service ?? 'aps')
  const [credentials, setCredentials] = useState(source?.auth.credentials ?? 'default')
  const [password, setPassword] = useState('')
  const [token, setToken] = useState('')
  const [accessKeyId, setAccessKey] = useState('')
  const [secretAccessKey, setSecret] = useState('')
  const [sessionToken, setSessionToken] = useState('')
  const maySave = can(source ? 'data:datasources:update' : 'data:datasources:create')
  const mayTest = can('data:datasources:test')
  const save = useMutation({
    mutationFn: (input: PrometheusConnectionInput) => adminApi.prometheus.saveConnection(input, source?.id),
    onSuccess: saved,
    onError: (error) => {
      const fields = fieldText(error)
      if (Object.keys(fields).length > 0) setTab(fields.grants ? 'access' : 'connection')
    },
  })
  const test = useMutation({
    mutationFn: (input: PrometheusConnectionInput) => adminApi.prometheus.test(input, source?.id),
  })
  const error = save.error ?? test.error
  const serverErrors = fieldText(error)
  const unchangedAuth = source?.baseUrl === baseUrl.trim().replace(/\/+$/, '') && source.auth.mode === mode &&
    (mode !== 'basic' || source.auth.username === username.trim()) &&
    (mode !== 'sigv4' || (source.auth.credentials === credentials && source.auth.region === region.trim() &&
      (source.auth.service ?? 'aps') === (service.trim() || 'aps')))
  const keepSecret = unchangedAuth && source?.hasCredential

  const url = httpURL(baseUrl)
  const validation = {
    name: !name.trim() ? t('validation.required') : utf8Length(name.trim()) > 160 ? t('validation.maxBytes', { count: 160 }) : undefined,
    baseUrl: !baseUrl.trim() ? t('validation.required')
      : !url || url.username || url.password || /[?#]/.test(baseUrl) || utf8Length(baseUrl) > 2048 ? t('validation.endpointURL')
        : mode !== 'none' && url.protocol !== 'https:' ? t('validation.requireHTTPS') : undefined,
    username: mode === 'basic' && (!username.trim() || username.includes(':') || utf8Length(username.trim()) > 256)
      ? t(username.trim() ? 'validation.basicUsername' : 'validation.required') : undefined,
    password: mode === 'basic' && !keepSecret && !password ? t('validation.required') : undefined,
    token: mode === 'bearer' && (!token.trim() && (!keepSecret || token !== '') || /[ \t\r\n]/.test(token.trim()))
      ? t(token.trim() ? 'validation.tokenWhitespace' : 'validation.required') : undefined,
    region: mode === 'sigv4' && !awsIdentifier.test(region.trim())
      ? t(region.trim() ? 'validation.awsIdentifier' : 'validation.required') : undefined,
    service: mode === 'sigv4' && service.trim() && !awsIdentifier.test(service.trim()) ? t('validation.awsIdentifier') : undefined,
    accessKeyId: mode === 'sigv4' && credentials === 'static' &&
      (!accessKeyId.trim() && (!keepSecret || secretAccessKey || sessionToken || accessKeyId) || /[ \t\r\n,=/]/.test(accessKeyId.trim()))
      ? t(accessKeyId.trim() ? 'validation.format' : 'validation.required') : undefined,
    secretAccessKey: mode === 'sigv4' && credentials === 'static' &&
      !secretAccessKey.trim() && (!keepSecret || accessKeyId || sessionToken || secretAccessKey) ? t('validation.required') : undefined,
    sessionToken: mode === 'sigv4' && credentials === 'static' && /[ \t\r\n]/.test(sessionToken.trim()) ? t('validation.tokenWhitespace') : undefined,
  }
  const errors = { ...serverErrors }
  const problems = (action: 'save' | 'test') => Object.entries(validation).filter(([key, message]) => message && (action === 'save' || key !== 'name'))
  if (attempt) {
    for (const [key, message] of problems(attempt)) if (message) errors[key] = message
  }
  const check = (action: 'save' | 'test') => {
    setAttempt(action)
    if (!problems(action).length) return true
    setTab('connection')
    return false
  }

  const payload = (): PrometheusConnectionInput => ({
    name,
    baseUrl,
    restricted,
    grants,
    allowPersonal,
    auth: mode === 'basic' ? { mode, username } :
      mode === 'sigv4' ? { mode, region, service, credentials } : { mode },
    credential: mode === 'basic' && password ? { password } :
      mode === 'bearer' && token ? { token } :
      mode === 'sigv4' && credentials === 'static' && (accessKeyId || secretAccessKey || sessionToken)
        ? { accessKeyId, secretAccessKey, sessionToken } : undefined,
    version: source?.version,
  })
  const edit = <T,>(set: (value: T) => void, value: T) => {
    set(value)
    if (test.status !== 'idle') test.reset()
    if (save.status !== 'idle') save.reset()
  }
  const busy = save.isPending || test.isPending
  const originalGrants = new Set((source?.grants ?? []).map(principalKey))
  const dirty = name !== (source?.name ?? '') || baseUrl !== (source?.baseUrl ?? '') || mode !== (source?.auth.mode ?? 'none') ||
    username !== (source?.auth.username ?? '') || region !== (source?.auth.region ?? '') || service !== (source?.auth.service ?? 'aps') ||
    credentials !== (source?.auth.credentials ?? 'default') || Boolean(password || token || accessKeyId || secretAccessKey || sessionToken) ||
    allowPersonal !== (source?.allowPersonal ?? false) || restricted !== (source?.restricted ?? false) ||
    grants.length !== originalGrants.size || grants.some((grant) => !originalGrants.has(principalKey(grant)))
  const dismissal = useDraftDismissal(maySave && dirty, busy, close)
  const secretHint = keepSecret ? t('prometheus.secretSaved') : undefined
  const secretPlaceholder = keepSecret ? t('prometheus.replaceSecret') : undefined
  return (
    <><Modal open busy={busy} onClose={dismissal.requestClose}
      title={source?.name ?? t('prometheus.newConnection')} size="md"
      footer={<>
        <Button variant="ghost" onClick={dismissal.requestClose} disabled={busy}>{t('common.cancel')}</Button>
        {maySave ? <Button variant="primary" type="submit" form="prometheus-connection-form" disabled={busy} loading={save.isPending}>
          {t(source ? 'common.save' : 'common.create')}
        </Button> : null}
      </>}>
      <form className={tab === 'access' ? 'prometheus-form domain-access-form' : 'prometheus-form'} id="prometheus-connection-form" noValidate onSubmit={(event) => {
        event.preventDefault()
        if (maySave && !busy && check('save')) {
          test.reset()
          save.mutate(payload())
        }
      }}>
        <div className="connection-nav">
          <Tabs value={tab} onChange={setTab} label={t('prometheus.connection')} items={[
            { value: 'connection', label: t('prometheus.connection') },
            { value: 'access', label: t('prometheus.access') },
          ]} />
          {mayTest && tab === 'connection' ? (
            <IconButton type="button" disabled={busy}
              label={t(test.isPending ? 'prometheus.testing' : 'datasource.test')} loading={test.isPending}
              onClick={() => {
                if (!check('test')) return
                save.reset()
                test.mutate({ ...payload(), name: name.trim() || t('prometheus.connection') })
              }}>
              <PulseIcon size={16} />
            </IconButton>
          ) : null}
        </div>
        {tab === 'access' ? <ConnectionAccess restricted={restricted} setRestricted={(value) => edit(setRestricted, value)}
          personal={allowPersonal} removePersonal={() => edit(setAllowPersonal, false)}
          grants={grants} setGrants={(value) => edit(setGrants, value)} disabled={busy || !maySave} error={errors.grants} /> : <>
          <Field label={t('prometheus.name')} error={errors.name} validation={validation.name}>
            <Input value={name} disabled={busy} required onChange={(e) => edit(setName, e.target.value)} />
          </Field>
          <Field label={t('prometheus.baseUrl')} error={errors.baseUrl} validation={validation.baseUrl} help={t('prometheus.baseUrlHelp')}>
            <Input type="url" value={baseUrl} disabled={busy} required onChange={(e) => edit(setBaseURL, e.target.value)} />
          </Field>
          <div className={mode === 'sigv4' ? 'prometheus-fields' : undefined}>
            <Field label={t('prometheus.auth')} error={errors.mode}>
              <Select value={mode} disabled={busy} onChange={(e) => {
                edit(setMode, e.target.value as PrometheusAuthMode)
                setPassword('')
                setToken('')
                setAccessKey('')
                setSecret('')
                setSessionToken('')
              }}>
                {authModes.map((value) => <option key={value} value={value}>{t(`prometheus.auth.${value}`)}</option>)}
              </Select>
            </Field>
            {mode === 'sigv4' ? <Field label={t('prometheus.credentials')} error={errors.credentials} help={t('prometheus.credentialsHelp')}>
              <Select value={credentials} disabled={busy} onChange={(e) => edit(setCredentials, e.target.value as 'default' | 'static')}>
                <option value="default">{t('prometheus.awsDefault')}</option>
                <option value="static">{t('prometheus.awsStatic')}</option>
              </Select>
            </Field> : null}
          </div>
          {mode === 'basic' ? <>
            <Field label={t('prometheus.username')} error={errors.username} validation={validation.username}>
              <Input value={username} required disabled={busy} autoComplete="off" onChange={(e) => edit(setUsername, e.target.value)} />
            </Field>
            <Field label={t('prometheus.password')} error={errors.password ?? errors.credential} validation={validation.password} help={secretHint}>
              <Input type="password" autoComplete="new-password" value={password} required={!keepSecret} placeholder={secretPlaceholder}
                disabled={busy} onChange={(e) => edit(setPassword, e.target.value)} />
            </Field>
          </> : null}
          {mode === 'bearer' ? <Field label={t('prometheus.token')} error={errors.token ?? errors.credential} validation={validation.token} help={secretHint}>
            <Input type="password" autoComplete="new-password" value={token} required={!keepSecret} placeholder={secretPlaceholder}
              disabled={busy} onChange={(e) => edit(setToken, e.target.value)} />
          </Field> : null}
          {mode === 'sigv4' ? <>
            <div className="prometheus-fields">
              <Field label={t('prometheus.region')} error={errors.region} validation={validation.region}>
                <Input value={region} required placeholder="us-east-1" disabled={busy} onChange={(e) => edit(setRegion, e.target.value)} />
              </Field>
              <Field label={t('prometheus.service')} error={errors.service} validation={validation.service} help={t('prometheus.serviceHelp')}>
                <Input value={service} placeholder="aps" disabled={busy} onChange={(e) => edit(setService, e.target.value)} />
              </Field>
            </div>
            {credentials === 'static' ? <>
              <div className="prometheus-fields">
                <Field label={t('prometheus.accessKey')} error={errors.accessKeyId} validation={validation.accessKeyId}>
                  <Input autoComplete="off" value={accessKeyId} required={!keepSecret || Boolean(secretAccessKey || sessionToken)} placeholder={secretPlaceholder}
                    disabled={busy} onChange={(e) => edit(setAccessKey, e.target.value)} />
                </Field>
                <Field label={t('prometheus.secretKey')} error={errors.secretAccessKey ?? errors.credential} validation={validation.secretAccessKey} help={secretHint}>
                  <Input type="password" autoComplete="new-password" value={secretAccessKey} required={!keepSecret || Boolean(accessKeyId || sessionToken)} placeholder={secretPlaceholder}
                    disabled={busy} onChange={(e) => edit(setSecret, e.target.value)} />
                </Field>
              </div>
              <Field label={t('prometheus.sessionToken')} error={errors.sessionToken} validation={validation.sessionToken}>
                <Input type="password" autoComplete="new-password" value={sessionToken}
                  disabled={busy} onChange={(e) => edit(setSessionToken, e.target.value)} />
              </Field>
            </> : null}
          </> : null}
        </>}
        {error && (!Object.keys(serverErrors).length || serverErrors.version || serverErrors.body) ? <p className="field-error" role="alert">{errorText(error)}</p> : null}
        {test.isSuccess && tab === 'connection' ? <p className="prometheus-success" role="status">{t('prometheus.connectionOK')}</p> : null}
      </form>
    </Modal>{dismissal.confirmation}</>
  )
}
