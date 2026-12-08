import { validateFields } from '@console/lib/validation'
import { useState } from 'react'
import { useLocation } from 'react-router-dom'
import { Button, Field, Input, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { AccountPage } from '../components/AccountPage'
import { rememberMCPConsent } from '../routing/mcpConsent'

// Two doors: this deployment's own form, or the one it points at.
export function LoginPage() {
  const { t, errorText } = useI18n()
  const { config, configFailed, retryConfig, login } = useAuth()
  const location = useLocation()
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (event: React.SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!validateFields(event.currentTarget)) return
    setBusy(true)
    setError('')
    try {
      await login(identifier, password)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  // The door is the deployment's to name, and until it has named one this page does not draw either:
  // guessing "external" flashes a sign-in nobody can perform, and guessing "standalone" asks for a
  // password a process that trusts an issuer will refuse.
  if (!config) {
    return (
      <AccountPage title={t('auth.signIn')}>
        {configFailed ? <>
          <p className="login-hint" role="alert">{t('auth.configFailed')}</p>
          <Button onClick={retryConfig}>{t('common.retry')}</Button>
        </> : <Spinner />}
      </AccountPage>
    )
  }

  if (config.mode !== 'standalone') {
    return (
      <AccountPage title={t('auth.signIn')}>
        <p className="login-hint">{t('auth.subtitle')}</p>
        {config.loginUrl ? (
          <Button variant="primary" onClick={() => {
            rememberMCPConsent(location.search)
            window.location.assign(config.loginUrl as string)
          }}>
            {t('auth.continue')}
          </Button>
        ) : (
          <p className="login-hint">{t('auth.externalMissing')}</p>
        )}
      </AccountPage>
    )
  }

  return (
    <AccountPage title={t('auth.signIn')} onSubmit={submit}>
      <Field label={t('auth.identifier')} htmlFor="identifier">
        <Input
          id="identifier" required
          value={identifier}
          onChange={(event) => setIdentifier(event.target.value)}
          autoComplete="username"
        />
      </Field>
      <Field label={t('auth.password')} htmlFor="password">
        <Input
          id="password" required
          type="password"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          autoComplete="current-password"
        />
      </Field>
      {error ? <p className="field-error" role="alert">{error}</p> : null}
      <Button variant="primary" type="submit" loading={busy}>
        {t('auth.continue')}
      </Button>
    </AccountPage>
  )
}
