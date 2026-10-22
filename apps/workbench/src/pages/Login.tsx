import { useState } from 'react'
import { Button, Field, Input } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'

// Two doors: this deployment's own form, or the one it points at.
export function LoginPage() {
  const { t, errorText } = useI18n()
  const { config, login } = useAuth()
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (event: React.SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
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

  if (config?.mode !== 'standalone') {
    return (
      <div className="login-shell">
        <div className="login-card">
          <h1 className="login-title">Facetivo Workbench</h1>
          <p className="login-hint">{t('auth.subtitle')}</p>
          {config?.loginUrl ? (
            <Button variant="primary" onClick={() => window.location.assign(config.loginUrl as string)}>
              {t('auth.continue')}
            </Button>
          ) : (
            <p className="login-hint">{t('auth.externalMissing')}</p>
          )}
        </div>
      </div>
    )
  }

  return (
    <div className="login-shell">
      <form className="login-card" onSubmit={submit}>
        <h1 className="login-title">Facetivo Workbench</h1>
        <Field label={t('auth.identifier')} htmlFor="identifier">
          <Input
            id="identifier"
            value={identifier}
            onChange={(event) => setIdentifier(event.target.value)}
            autoComplete="username"
          />
        </Field>
        <Field label={t('auth.password')} htmlFor="password">
          <Input
            id="password"
            type="password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            autoComplete="current-password"
          />
        </Field>
        {error ? <p className="field-error">{error}</p> : null}
        <Button variant="primary" type="submit" loading={busy} disabled={!identifier || !password}>
          {t('auth.continue')}
        </Button>
      </form>
    </div>
  )
}
