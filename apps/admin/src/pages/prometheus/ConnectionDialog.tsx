import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button, Field, Input, Modal, Select, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { PrometheusAuthMode, PrometheusConnection, PrometheusConnectionInput } from '@console/types'

import { ConnectionAccess } from './ConnectionAccess'

const authModes = ['none', 'basic', 'bearer', 'sigv4'] as const

export function ConnectionDialog({ source, close, saved, initialTab = 'connection' }: {
  source: PrometheusConnection | null; initialTab?: 'connection' | 'access'; close: () => void; saved: () => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const [tab, setTab] = useState<'connection' | 'access'>(initialTab)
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
  const errors = fieldText(error)
  const unchangedAuth = source?.baseUrl === baseUrl.trim().replace(/\/+$/, '') && source.auth.mode === mode &&
    (mode !== 'basic' || source.auth.username === username.trim()) &&
    (mode !== 'sigv4' || (source.auth.credentials === credentials && source.auth.region === region.trim() &&
      (source.auth.service ?? 'aps') === (service.trim() || 'aps')))
  const keepSecret = unchangedAuth && source?.hasCredential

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
  const secretHint = keepSecret ? t('prometheus.secretSaved') : undefined
  const secretPlaceholder = keepSecret ? t('prometheus.replaceSecret') : undefined
  return (
    <Modal open onClose={busy ? () => undefined : close}
      title={source?.name ?? t('prometheus.newConnection')} size="md"
      footer={<>
        {mayTest && tab === 'connection' ? <Button disabled={!baseUrl.trim() || busy} onClick={() => {
          save.reset()
          test.mutate({ ...payload(), name: name.trim() || t('prometheus.connection') })
        }}>{test.isPending ? t('prometheus.testing') : t('datasource.test')}</Button> : null}
        <Button onClick={close} disabled={busy}>{t('common.cancel')}</Button>
        {maySave ? <Button variant="primary" type="submit" form="prometheus-connection-form" disabled={busy}>
          {save.isPending ? t('prometheus.saving') : t('common.save')}
        </Button> : null}
      </>}>
      <form className={tab === 'access' ? 'prometheus-form domain-access-form' : 'prometheus-form'} id="prometheus-connection-form" noValidate onSubmit={(event) => {
        event.preventDefault()
        if (maySave && !busy) {
          test.reset()
          save.mutate(payload())
        }
      }}>
        <Tabs value={tab} onChange={setTab} label={t('prometheus.connection')} items={[
          { value: 'connection', label: t('prometheus.connection') },
          { value: 'access', label: t('prometheus.access') },
        ]} />
        {tab === 'access' ? <ConnectionAccess restricted={restricted} setRestricted={(value) => edit(setRestricted, value)}
          personal={allowPersonal} removePersonal={() => edit(setAllowPersonal, false)}
          grants={grants} setGrants={(value) => edit(setGrants, value)} disabled={busy || !maySave} error={errors.grants} /> : <>
          <Field label={t('prometheus.name')} error={errors.name}>
            <Input value={name} disabled={busy} required onChange={(e) => edit(setName, e.target.value)} />
          </Field>
          <Field label={t('prometheus.baseUrl')} error={errors.baseUrl} help={t('prometheus.baseUrlHelp')}>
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
            <Field label={t('prometheus.username')} error={errors.username}>
              <Input value={username} disabled={busy} autoComplete="off" onChange={(e) => edit(setUsername, e.target.value)} />
            </Field>
            <Field label={t('prometheus.password')} error={errors.password ?? errors.credential} help={secretHint}>
              <Input type="password" autoComplete="new-password" value={password} placeholder={secretPlaceholder}
                disabled={busy} onChange={(e) => edit(setPassword, e.target.value)} />
            </Field>
          </> : null}
          {mode === 'bearer' ? <Field label={t('prometheus.token')} error={errors.token ?? errors.credential} help={secretHint}>
            <Input type="password" autoComplete="new-password" value={token} placeholder={secretPlaceholder}
              disabled={busy} onChange={(e) => edit(setToken, e.target.value)} />
          </Field> : null}
          {mode === 'sigv4' ? <>
            <div className="prometheus-fields">
              <Field label={t('prometheus.region')} error={errors.region}>
                <Input value={region} placeholder="us-east-1" disabled={busy} onChange={(e) => edit(setRegion, e.target.value)} />
              </Field>
              <Field label={t('prometheus.service')} error={errors.service} help={t('prometheus.serviceHelp')}>
                <Input value={service} placeholder="aps" disabled={busy} onChange={(e) => edit(setService, e.target.value)} />
              </Field>
            </div>
            {credentials === 'static' ? <>
              <div className="prometheus-fields">
                <Field label={t('prometheus.accessKey')} error={errors.accessKeyId}>
                  <Input autoComplete="off" value={accessKeyId} placeholder={secretPlaceholder}
                    disabled={busy} onChange={(e) => edit(setAccessKey, e.target.value)} />
                </Field>
                <Field label={t('prometheus.secretKey')} error={errors.secretAccessKey ?? errors.credential} help={secretHint}>
                  <Input type="password" autoComplete="new-password" value={secretAccessKey} placeholder={secretPlaceholder}
                    disabled={busy} onChange={(e) => edit(setSecret, e.target.value)} />
                </Field>
              </div>
              <Field label={t('prometheus.sessionToken')} error={errors.sessionToken}>
                <Input type="password" autoComplete="new-password" value={sessionToken}
                  disabled={busy} onChange={(e) => edit(setSessionToken, e.target.value)} />
              </Field>
            </> : null}
          </> : null}
        </>}
        {error && !Object.keys(errors).length ? <p className="field-error" role="alert">{errorText(error)}</p> : null}
        {test.isSuccess && tab === 'connection' ? <p className="prometheus-success" role="status">{t('prometheus.connectionOK')}</p> : null}
      </form>
    </Modal>
  )
}
