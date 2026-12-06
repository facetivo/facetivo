import { useEffect, useMemo, useState } from 'react'
import type { RefObject } from 'react'
import { parse } from 'yaml'
import { Field, IconButton, Input, Select, Textarea } from '@console/components/ui'
import { CheckIcon, CopyIcon } from '@console/components/icons'
import { CodeField } from '@console/components/editor/CodeField'
import { useI18n } from '@console/i18n'
import { httpURL, utf8Length } from '@console/lib/validation'
import type { ExternalToolAuth, ExternalToolAuthMode, ExternalToolConnection, ExternalToolConnectionInput, ExternalToolCredential } from '@console/types'
import { copyText } from '../../clipboard'

const modes: readonly ExternalToolAuthMode[] = ['none', 'basic', 'bearer', 'oauth', 'mtls', 'workload']

export function externalToolInput(connection?: ExternalToolConnection): ExternalToolConnectionInput {
  return connection ? { name: connection.name, kind: connection.kind, endpoint: connection.endpoint,
    auth: connection.auth, version: connection.version }
    : { name: '', kind: 'openapi', endpoint: '', auth: { mode: 'none' } }
}

const specFormatOf = (spec?: string) => spec?.trimStart().startsWith('{') ? 'json' : 'yaml'

function validSpec(source: string, format: 'json' | 'yaml') {
  try {
    const document: unknown = format === 'json' ? JSON.parse(source) : parse(source)
    return Boolean(document && typeof document === 'object' && 'openapi' in document &&
      typeof document.openapi === 'string' && 'paths' in document && document.paths && typeof document.paths === 'object')
  } catch { return false }
}

export function ToolConnectionFields({ value, change, saved, errors, identities, loadingIdentities, oauthAvailable, callbackBase, nameRef }: {
  value: ExternalToolConnectionInput
  change: (value: ExternalToolConnectionInput) => void
  saved?: ExternalToolConnection
  errors: Record<string, string>
  identities: { id: string; name: string }[]
  loadingIdentities: boolean
  oauthAvailable?: boolean
  callbackBase?: string
  nameRef: RefObject<HTMLInputElement | null>
}) {
  const { t } = useI18n()
  const [specFormat, setSpecFormat] = useState<'json' | 'yaml'>(() => specFormatOf(value.spec))
  const update = <K extends keyof ExternalToolConnectionInput>(key: K, next: ExternalToolConnectionInput[K]) => change({ ...value, [key]: next })
  const updateAuth = <K extends keyof ExternalToolAuth>(key: K, next: ExternalToolAuth[K]) => update('auth', { ...value.auth, [key]: next })
  const updateSecret = (key: keyof ExternalToolCredential, next: string) => {
    const credential = { ...value.credential, [key]: next || undefined }
    update('credential', Object.values(credential).some(Boolean) ? credential : undefined)
  }
  const mode = value.auth.mode
  const savedAuth = saved?.auth
  const retained = saved?.hasCredential && saved.endpoint === value.endpoint.trim() && savedAuth?.mode === mode &&
    (mode !== 'basic' || (savedAuth.username ?? '') === value.auth.username?.trim()) &&
    (mode !== 'oauth' || ['authorizationUrl', 'tokenUrl', 'issuer', 'resource', 'clientId', 'clientAuthMethod'].every((key) => {
      const field = key as Exclude<keyof ExternalToolAuth, 'scopes'>
      return (savedAuth[field] ?? '') === (value.auth[field]?.trim() ?? '')
    }) && [...(savedAuth.scopes ?? [])].sort().join(' ') === [...new Set(value.auth.scopes ?? [])].sort().join(' '))
  const preserved = retained ? t('externalTools.savedCredential') : undefined
  const URLIssue = (raw?: string) => {
    if (!raw?.trim()) return undefined
    const url = httpURL(raw)
    return !url || url.protocol !== 'https:' || url.username || url.password || url.hash ? t('externalTools.invalidURL') : undefined
  }
  const oauthDetails = value.kind === 'openapi' || Boolean(value.auth.authorizationUrl || value.auth.tokenUrl || value.auth.issuer)
  const secretRequired = mode === 'oauth' && Boolean(value.auth.clientAuthMethod && value.auth.clientAuthMethod !== 'none') && !retained
  const username = value.auth.username ?? ''
  const token = value.credential?.token ?? ''
  const issuer = value.auth.issuer?.trim() ?? ''
  const previewCallback = useCallbackURL(callbackBase, issuer)
  const callback = previewCallback ?? (savedAuth?.issuer === issuer ? saved?.callbackUrl : undefined)
  const specIssue = useMemo(() => value.spec?.trim() ? utf8Length(value.spec) > 768 * 1024
    ? t('validation.maxBytes', { count: 768 * 1024 }) : !validSpec(value.spec, specFormat)
      ? t('externalTools.specInvalid') : undefined : undefined, [value.spec, specFormat, t])
  const endpointLabel = t(value.kind === 'openapi' ? 'externalTools.origin' : 'externalTools.endpoint')
  return <>
    <div className="external-tool-form-grid">
      <Field label={t('externalTools.name')} error={errors.name}><Input ref={nameRef} value={value.name} required maxLength={120}
        onChange={(event) => update('name', event.target.value)} /></Field>
      <Field label={t('externalTools.protocol')} error={errors.kind}><Select value={value.kind} disabled={Boolean(saved)}
        onChange={(event) => change({ ...value, kind: event.target.value === 'mcp' ? 'mcp' : 'openapi', spec: undefined })}>
        <option value="openapi">OpenAPI</option><option value="mcp">MCP</option>
      </Select></Field>
    </div>
    <Field label={endpointLabel} error={errors.endpoint} validation={URLIssue(value.endpoint)}>
      <Input type="url" value={value.endpoint} required maxLength={2048} onChange={(event) => update('endpoint', event.target.value)} />
    </Field>
    {value.kind === 'openapi' ? <div className="external-tool-spec">
      <div className="external-tool-section-head">
        <span>{t('externalTools.spec')}</span>
        <Select aria-label={t('externalTools.specFormat')} value={specFormat} onChange={(event) => setSpecFormat(event.target.value === 'json' ? 'json' : 'yaml')}>
          <option value="yaml">YAML</option><option value="json">JSON</option>
        </Select>
      </div>
      <Field label={t('externalTools.spec')} hideLabel error={errors.spec}
        validation={specIssue || (!value.spec?.trim() && !saved?.hasSpec ? t('validation.required') : undefined)} required={!saved?.hasSpec}
        help={saved?.hasSpec ? t('externalTools.specSaved') : undefined}>
        <CodeField label={t('externalTools.spec')} language={specFormat} value={value.spec ?? ''}
          resize={{ label: t('externalTools.resizeSpec'), initialHeight: 288, minHeight: 176, maxHeight: 640 }}
          onChange={(spec) => update('spec', spec || undefined)} placeholder={t('externalTools.specPrompt')} />
      </Field>
    </div> : null}
    <Field label={t('externalTools.authentication')} error={errors['auth.mode'] || errors.auth}>
      <Select value={mode} onChange={(event) => change({ ...value, auth: { mode: event.target.value as ExternalToolAuthMode }, credential: undefined })}>
        {modes.map((option) => <option value={option} key={option} disabled={option === 'oauth' && oauthAvailable === false}>
          {t(`externalTools.${option}`)}{option === 'oauth' && oauthAvailable === false ? ` · ${t('externalTools.oauthUnavailable')}` : ''}
        </option>)}
      </Select>
    </Field>
    {mode === 'basic' ? <div className="external-tool-form-grid">
      <Field label={t('externalTools.username')} error={errors['auth.username']}
        validation={/[:\r\n]/.test(username) ? t('externalTools.usernameInvalid') : undefined}><Input value={username} required autoComplete="off"
        onChange={(event) => updateAuth('username', event.target.value)} /></Field>
      <Field label={t('externalTools.password')} error={errors['credential.password']} help={preserved}><Input type="password"
        required={!retained} value={value.credential?.password ?? ''} autoComplete="new-password" onChange={(event) => updateSecret('password', event.target.value)} /></Field>
    </div> : null}
    {mode === 'bearer' ? <Field label={t('externalTools.token')} error={errors['credential.token']} help={preserved}
      validation={/\s/.test(token) ? t('externalTools.tokenInvalid') : undefined}>
      <Input type="password" required={!retained} value={token} autoComplete="new-password" onChange={(event) => updateSecret('token', event.target.value)} />
    </Field> : null}
    {mode === 'oauth' ? <fieldset className="external-tool-oauth dialog-stack">
      <legend className="wb-visually-hidden">{t('externalTools.oauthSetup')}</legend>
      <div className="external-tool-form-grid">
        <Field label={t('externalTools.authorizationUrl')} error={errors['auth.authorizationUrl']} validation={URLIssue(value.auth.authorizationUrl)}>
          <Input type="url" value={value.auth.authorizationUrl ?? ''} required={oauthDetails} onChange={(event) => updateAuth('authorizationUrl', event.target.value || undefined)} />
        </Field>
        <Field label={t('externalTools.tokenUrl')} error={errors['auth.tokenUrl']} validation={URLIssue(value.auth.tokenUrl)}>
          <Input type="url" value={value.auth.tokenUrl ?? ''} required={oauthDetails} onChange={(event) => updateAuth('tokenUrl', event.target.value || undefined)} />
        </Field>
        <Field label={t('externalTools.issuer')} error={errors['auth.issuer']} validation={URLIssue(value.auth.issuer)}>
          <Input type="url" value={value.auth.issuer ?? ''} required={oauthDetails} onChange={(event) => updateAuth('issuer', event.target.value || undefined)} />
        </Field>
        <Field label={t('externalTools.resource')} error={errors['auth.resource']} validation={URLIssue(value.auth.resource)}>
          <Input type="url" value={value.auth.resource ?? ''} onChange={(event) => updateAuth('resource', event.target.value || undefined)} />
        </Field>
        <Field label={t('externalTools.clientId')} help={value.kind === 'mcp' ? t('externalTools.oauthDiscovery') : undefined} error={errors['auth.clientId']}>
          <Input value={value.auth.clientId ?? ''} required autoComplete="off" onChange={(event) => updateAuth('clientId', event.target.value || undefined)} />
        </Field>
        <Field label={t('externalTools.clientAuth')} error={errors['auth.clientAuthMethod']}>
          <Select value={value.auth.clientAuthMethod ?? 'none'} onChange={(event) => change({ ...value,
            auth: { ...value.auth, clientAuthMethod: event.target.value === 'none' ? undefined : event.target.value }, credential: undefined })}>
            <option value="none">{t('externalTools.clientAuthNone')}</option>
            <option value="client_secret_basic">{t('externalTools.clientAuthBasic')}</option>
            <option value="client_secret_post">{t('externalTools.clientAuthPost')}</option>
          </Select>
        </Field>
      </div>
      {value.auth.clientAuthMethod && value.auth.clientAuthMethod !== 'none' ? <Field label={t('externalTools.clientSecret')} help={preserved} error={errors['credential.clientSecret']}>
        <Input type="password" required={secretRequired} value={value.credential?.clientSecret ?? ''} autoComplete="new-password"
          onChange={(event) => updateSecret('clientSecret', event.target.value)} />
      </Field> : null}
      <Field label={t('externalTools.oauthScopes')} help={t('externalTools.oauthScopesHint')} error={errors['auth.scopes']}>
        <OAuthScopes value={value.auth.scopes ?? []} onChange={(scopes) => updateAuth('scopes', scopes)} />
      </Field>
      {callback ? <OAuthCallbackURL value={callback} /> : null}
    </fieldset> : null}
    {mode === 'mtls' ? <>
      {(['certificate', 'privateKey', 'caCertificate'] as const).map((key, index) => <Field key={key}
        label={t(index === 0 ? 'externalTools.cert' : index === 1 ? 'externalTools.privateKey' : 'externalTools.ca')}
        help={index === 0 ? preserved : undefined} error={errors[`credential.${key}`]}>
        <Textarea rows={3} spellCheck={false} required={index !== 2 && (!retained || Boolean(value.credential))}
          value={value.credential?.[key] ?? ''} onChange={(event) => updateSecret(key, event.target.value)} />
      </Field>)}
    </> : null}
    {mode === 'workload' ? <Field label={t('externalTools.workload')} error={errors['auth.workloadIdentity']}>
      <Select value={value.auth.workloadIdentity ?? ''} required disabled={loadingIdentities}
        onChange={(event) => updateAuth('workloadIdentity', event.target.value || undefined)}>
        <option value="">{t(identities.length || loadingIdentities ? 'externalTools.selectIdentity' : 'externalTools.noIdentities')}</option>
        {value.auth.workloadIdentity && !identities.some((item) => item.id === value.auth.workloadIdentity) ?
          <option value={value.auth.workloadIdentity}>{value.auth.workloadIdentity}</option> : null}
        {identities.map((item) => <option value={item.id} key={item.id}>{item.name}</option>)}
      </Select>
    </Field> : null}
  </>
}

function useCallbackURL(base: string | undefined, issuer: string): string | undefined {
  const [result, setResult] = useState<{ base: string; issuer: string; url: string }>()
  useEffect(() => {
    if (!base || !issuer || !crypto.subtle) return
    let active = true
    const parsed = httpURL(issuer)
    if (!parsed || parsed.protocol !== 'https:' || parsed.search || parsed.hash || parsed.username || parsed.password) return
    void crypto.subtle.digest('SHA-256', new TextEncoder().encode(issuer)).then((hash) => {
      if (!active) return
      const suffix = Array.from(new Uint8Array(hash).subarray(0, 16), (byte) => byte.toString(16).padStart(2, '0')).join('')
      setResult({ issuer, base, url: base.replace(/\/$/, '') + '/' + suffix })
    }).catch(() => undefined)
    return () => { active = false }
  }, [base, issuer])
  return result?.base === base && result?.issuer === issuer ? result.url : undefined
}

export function OAuthCallbackURL({ value }: { value: string }) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  return <Field label={t('externalTools.callbackURL')} help={t('externalTools.callbackHelp')}>
    <div className="external-tool-copy">
      <Input readOnly value={value} onClick={(event) => event.currentTarget.select()} />
      <IconButton type="button" label={t(copied ? 'integrations.copied' : 'integrations.copy')}
        onClick={async () => setCopied(await copyText(value))}>{copied ? <CheckIcon size={15} /> : <CopyIcon size={15} />}</IconButton>
    </div>
  </Field>
}

function OAuthScopes({ value, onChange }: { value: string[]; onChange: (scopes: string[]) => void }) {
  const [text, setText] = useState(() => value.join(' '))
  return <Input value={text} spellCheck={false} onChange={(event) => {
    setText(event.target.value)
    onChange(event.target.value.trim().split(/\s+/).filter(Boolean))
  }} />
}
