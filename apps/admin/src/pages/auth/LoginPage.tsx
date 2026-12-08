import { validateFields } from '@console/lib/validation'
import { useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import type { SyntheticEvent } from 'react'
import { ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { useTheme } from '../../lib/theme'
import { Button, Field, IconButton, Input, Spinner } from '@console/components/ui'
import { AlertIcon, BrandMark, MoonIcon, SunIcon } from '@console/components/icons'
import { adminReturnTo } from '../../lib/auth-navigation'

// Which of the two doors to draw is the deployment's decision, not this page's:
// a standalone process owns the form, an external one only says where it is.
export function LoginPage() {
  const { user, ready, config, configFailed, retryConfig, login } = useAuth()
  const { theme, toggle } = useTheme()
  const { t, errorText, fieldText } = useI18n()
  const navigate = useNavigate()
  const location = useLocation()
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [submitting, setSubmitting] = useState(false)

  const from = adminReturnTo(location.search)
  const standalone = config?.mode === 'standalone'

  useEffect(() => {
    if (ready && user) navigate(from, { replace: true })
  }, [ready, user, from, navigate])

  // Which door to draw is not this page's decision, so it does not draw one before the deployment
  // has answered: the form, and "ask an administrator", are both wrong answers to "not yet".
  if (!config) {
    return (
      <div className="auth-shell">
        <div className="auth-card">
          <div className="auth-brand">
            <span className="brand-mark" aria-hidden="true">
              <BrandMark size={24} />
            </span>
            <span className="auth-brand-text">
              <span className="auth-brand-name">Facetivo</span>
              <span className="brand-sub">{t('auth.brandSub')}</span>
            </span>
          </div>
          <h1 className="auth-title">{t('auth.signIn')}</h1>
          {configFailed ? <div className="auth-form">
            <p className="auth-subtitle" role="alert">{t('auth.configFailed')}</p>
            <Button onClick={retryConfig}>{t('common.retry')}</Button>
          </div> : <Spinner />}
        </div>
      </div>
    )
  }

  const onSubmit = async (event: SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!validateFields(event.currentTarget)) return
    setError(null)
    setFields({})
    setSubmitting(true)
    try {
      await login(identifier, password)
    } catch (err) {
      if (err instanceof ApiError) {
        setError(errorText(err))
        setFields(fieldText(err))
      } else {
        setError(t('error.unreachable'))
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="auth-shell">
      <div className="auth-card">
        <div className="auth-brand">
          <span className="brand-mark" aria-hidden="true">
            <BrandMark size={24} />
          </span>
          <span className="auth-brand-text">
            <span className="auth-brand-name">Facetivo</span>
            <span className="brand-sub">{t('auth.brandSub')}</span>
          </span>
        </div>

        <header>
          <h1 className="auth-title">{t('auth.signIn')}</h1>
          <p className="auth-subtitle">{t('auth.subtitle')}</p>
        </header>

        {error ? (
          <div className="alert alert-error auth-alert" role="alert">
            <AlertIcon size={15} />
            <span>{error}</span>
          </div>
        ) : null}

        {standalone ? (
          <form className="auth-form" onSubmit={onSubmit} noValidate>
            <Field label={t('auth.identifier')} htmlFor="identifier" error={fields.identifier}>
              <Input
                id="identifier"
                type="text"
                autoComplete="username"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                placeholder={t('auth.identifierPlaceholder')}
                value={identifier}
                invalid={Boolean(fields.identifier)}
                onChange={(event) => setIdentifier(event.target.value)}
                required
              />
            </Field>

            <Field label={t('auth.password')} htmlFor="password" error={fields.password}>
              <Input
                id="password"
                type="password"
                autoComplete="current-password"
                placeholder="••••••••"
                value={password}
                invalid={Boolean(fields.password)}
                onChange={(event) => setPassword(event.target.value)}
                required
              />
            </Field>

            <Button type="submit" variant="primary" loading={submitting} className="btn-block">
              {t('auth.continue')}
            </Button>
          </form>
        ) : (
          <div className="auth-form">
            {config?.loginUrl ? (
              <Button
                variant="primary"
                className="btn-block"
                onClick={() => window.location.assign(config.loginUrl as string)}
              >
                {t('auth.continue')}
              </Button>
            ) : (
              <p className="auth-subtitle">{t('auth.externalMissing')}</p>
            )}
          </div>
        )}
      </div>

      <IconButton
        className="auth-theme"
        label={theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark')}
        onClick={toggle}
      >
        {theme === 'dark' ? <SunIcon size={16} /> : <MoonIcon size={16} />}
      </IconButton>
    </div>
  )
}
