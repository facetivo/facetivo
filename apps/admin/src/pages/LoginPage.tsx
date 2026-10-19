import { useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import type { FormEvent } from 'react'
import { ApiError } from '../lib/api'
import { useAuth } from '../state/auth'
import { useTheme } from '../lib/theme'
import { Button, Field, IconButton, Input } from '../components/ui'
import { AlertIcon, BrandMark, MoonIcon, SunIcon } from '../components/icons'

export function LoginPage() {
  const { user, ready, login } = useAuth()
  const { theme, toggle } = useTheme()
  const navigate = useNavigate()
  const location = useLocation()
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [submitting, setSubmitting] = useState(false)

  const from = (location.state as { from?: string } | null)?.from ?? '/overview'

  useEffect(() => {
    if (ready && user) navigate(from, { replace: true })
  }, [ready, user, from, navigate])

  const onSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setError(null)
    setFields({})
    setSubmitting(true)
    try {
      await login(identifier, password)
      navigate(from, { replace: true })
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message)
        setFields(err.fields)
      } else {
        setError('Unable to reach the API. Is the server running on :8080?')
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
            <span className="brand-sub">Admin Panel</span>
          </span>
        </div>

        <header>
          <h1 className="auth-title">Sign in</h1>
          <p className="auth-subtitle">Use your platform account to open the console.</p>
        </header>

        {error ? (
          <div className="alert alert-error auth-alert" role="alert">
            <AlertIcon size={15} />
            <span>{error}</span>
          </div>
        ) : null}

        <form className="auth-form" onSubmit={onSubmit} noValidate>
          <Field label="Username or email" htmlFor="identifier" error={fields.identifier}>
            <Input
              id="identifier"
              type="text"
              autoComplete="username"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              placeholder="ada  or  ada@company.com"
              value={identifier}
              invalid={Boolean(fields.identifier)}
              onChange={(event) => setIdentifier(event.target.value)}
              required
            />
          </Field>

          <Field label="Password" htmlFor="password" error={fields.password}>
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
            Continue
          </Button>
        </form>

        {import.meta.env.DEV ? (
          <p className="auth-hint">
            First run seeds an owner: <code>admin</code> / <code>facetivo-admin</code>
          </p>
        ) : null}
      </div>

      <IconButton
        className="auth-theme"
        label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
        onClick={toggle}
      >
        {theme === 'dark' ? <SunIcon size={16} /> : <MoonIcon size={16} />}
      </IconButton>
    </div>
  )
}
