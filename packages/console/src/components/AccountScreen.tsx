import { useState } from 'react'
import type { ChangeEvent, FormEvent, ReactNode } from 'react'
import { useI18n } from '../i18n'
import { AppearanceControls, type AppearanceProps } from './AppearanceControls'
import { passwordProblem, validateFields } from '../lib/validation'
import { useAuth } from '../state/auth'
import { AlertIcon, ArrowRightIcon, BrandMark, EyeIcon, EyeOffIcon, RefreshIcon } from './icons'
import { Button, Field, IconButton, Input, Spinner } from './ui'
import './account-screen.css'

interface AccountProps extends AppearanceProps {
  app: 'admin' | 'workbench'
}

function AccountScreen({ app, theme, toggleTheme, title, description, children }: AccountProps & {
  title: string
  description?: string
  children: ReactNode
}) {
  const { t } = useI18n()
  return (
    <main className="account-screen">
      <div className="account-panel">
        <div className="account-bar">
          <div className="account-brand"><BrandMark size={32} />Facetivo</div>
          <div className="account-preferences">
            <AppearanceControls theme={theme} toggleTheme={toggleTheme} />
          </div>
        </div>
        <div className="account-content">
          <header>
            <p className="account-product">{t(app === 'admin' ? 'auth.brandSub' : 'nav.workbench')}</p>
            <h1>{title}</h1>
            {description && <p className="account-description">{description}</p>}
          </header>
          {children}
        </div>
      </div>
      <div className="account-art" aria-hidden="true" />
    </main>
  )
}

function PasswordField({ id, label, value, onChange, error, hint, validation, readOnly, current = false }: {
  id: string
  label: string
  value: string
  onChange: (value: string) => void
  error?: string
  hint?: string
  validation?: string
  readOnly: boolean
  current?: boolean
}) {
  const { t } = useI18n()
  const [visible, setVisible] = useState(false)
  return (
    <Field label={label} htmlFor={id} error={error} hint={hint} validation={validation} required>
      <div className="account-password">
        <Input id={id} type={visible ? 'text' : 'password'} required value={value} readOnly={readOnly}
          autoComplete={current ? 'current-password' : 'new-password'}
          autoCorrect="off" autoCapitalize="none" spellCheck={false}
          onChange={(event) => onChange(event.target.value)} />
        <IconButton type="button" aria-controls={id} onClick={() => setVisible(!visible)}
          label={t(visible ? 'auth.hidePassword' : 'auth.showPassword', { label })}>
          {visible ? <EyeOffIcon size={18} /> : <EyeIcon size={18} />}
        </IconButton>
      </div>
    </Field>
  )
}

// Keep the original error so switching languages also translates a failed submission.
function useSubmission(action: () => Promise<void>, fieldIds: Record<string, string>) {
  const { errorText, fieldText } = useI18n()
  const [failure, setFailure] = useState<{ reason: unknown; edited: string[] }>()
  const [busy, setBusy] = useState(false)
  const fields: Record<string, string> = {}
  for (const [key, message] of Object.entries(fieldText(failure?.reason))) {
    const id = fieldIds[key]
    if (id && !failure?.edited.includes(id)) fields[id] = message
  }
  const dismiss = (event: ChangeEvent<HTMLFormElement>) => {
    if (!failure) return
    const id = event.target.id
    if (!Object.keys(fields).length) setFailure(undefined)
    else if (fields[id]) setFailure({ ...failure, edited: [...failure.edited, id] })
  }
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (busy || !validateFields(event.currentTarget)) return
    setFailure(undefined)
    setBusy(true)
    try {
      await action()
    } catch (reason) {
      setFailure({ reason, edited: [] })
    } finally {
      setBusy(false)
    }
  }
  return {
    submit, busy, fields, dismiss,
    alert: failure && !failure.edited.length && !Object.keys(fields).length
      ? <p role="alert" className="field-error"><AlertIcon size={16} />{errorText(failure.reason)}</p> : null,
  }
}

export function SignInScreen({ beforeRedirect, ...screen }: AccountProps & { beforeRedirect?: () => void }) {
  const { t } = useI18n()
  const { config, configFailed, retryConfig, login } = useAuth()
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const { submit, busy, fields, dismiss, alert } = useSubmission(() => login(identifier, password), {
    identifier: 'identifier', password: 'password',
  })
  const title = t('auth.signIn')

  // Only a confirmed standalone configuration may ask for credentials.
  if (!config) return (
    <AccountScreen {...screen} title={title}>
      {configFailed ? <>
        <p className="account-description" role="alert">{t('auth.configFailed')}</p>
        <Button type="button" variant="primary" icon={<RefreshIcon size={17} />} onClick={retryConfig}>
          {t('common.retry')}
        </Button>
      </> : <Spinner />}
    </AccountScreen>
  )

  if (config.mode !== 'standalone') return (
    <AccountScreen {...screen} title={title}>
      {config.loginUrl ? <>
        <p className="account-description">{t('auth.subtitle')}</p>
        <Button type="button" variant="primary" onClick={() => {
          beforeRedirect?.()
          window.location.assign(config.loginUrl)
        }}>{t('auth.continue')} <ArrowRightIcon size={18} /></Button>
      </> : <p className="account-description">{t('auth.externalMissing')}</p>}
    </AccountScreen>
  )

  return (
    <AccountScreen {...screen} title={title}>
      <form onSubmit={submit} onChange={dismiss} noValidate>
        <Field label={t('auth.identifier')} htmlFor="identifier" error={fields.identifier}>
          <Input id="identifier" readOnly={busy} required autoComplete="username" autoCapitalize="none" autoCorrect="off"
            spellCheck={false} placeholder={t('auth.identifierPlaceholder')} value={identifier}
            onChange={(event) => setIdentifier(event.target.value)} />
        </Field>
        <PasswordField readOnly={busy} id="password" label={t('auth.password')} value={password} onChange={setPassword}
          current error={fields.password} />
        {alert}
        <Button variant="primary" type="submit" loading={busy}>
          {t('auth.signIn')} {!busy && <ArrowRightIcon size={18} />}
        </Button>
      </form>
    </AccountScreen>
  )
}

export function PasswordScreen({ changePassword, cancel, ...screen }: AccountProps & {
  changePassword: (current: string, next: string) => Promise<void>
  cancel?: ReactNode
}) {
  const { t } = useI18n()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const issue = next ? passwordProblem(next) : undefined
  const { submit, busy, fields, dismiss, alert } = useSubmission(() => changePassword(current, next), {
    currentPassword: 'current-password', password: 'new-password', newPassword: 'new-password', confirm: 'confirm-password',
  })

  return (
    <AccountScreen {...screen} title={t('password.title')}
      description={t(cancel ? 'password.subtitle' : 'password.mustChange')}>
      <form onSubmit={submit} onChange={dismiss} noValidate>
        <PasswordField readOnly={busy} id="current-password" label={t('password.current')} value={current} onChange={setCurrent}
          current error={fields['current-password']} />
        <PasswordField readOnly={busy} id="new-password" label={t('password.new')} value={next} onChange={setNext}
          hint={t('password.hint')} validation={issue ? t(issue) : undefined} error={fields['new-password']} />
        <PasswordField readOnly={busy} id="confirm-password" label={t('password.confirm')} value={confirm} onChange={setConfirm}
          validation={confirm && confirm !== next ? t('password.mismatch') : undefined} error={fields['confirm-password']} />
        {alert}
        <Button variant="primary" type="submit" loading={busy}>{t('password.submit')}</Button>
        {cancel}
      </form>
    </AccountScreen>
  )
}
