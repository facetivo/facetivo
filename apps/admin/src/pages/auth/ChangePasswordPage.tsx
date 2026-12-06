import { passwordProblem, validateFields } from '@console/lib/validation'
import { useState } from 'react'
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom'
import type { SyntheticEvent } from 'react'
import { ApiError, adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { Button, Field, Input, Spinner } from '@console/components/ui'
import { AlertIcon, BrandMark } from '@console/components/icons'
import { adminReturnTo } from '../../lib/auth-navigation'

/**
 * A password is changed with the one it replaces, not with the session that
 * happens to be open: a browser left signed in on a shared machine must not be
 * enough to lock its owner out.
 *
 * It is also the first page a new account lands on, because the password it was
 * handed is the administrator's, not its own.
 */
export function ChangePasswordPage() {
  const { user, ready, refresh, config } = useAuth()
  const { t, errorText, fieldText } = useI18n()
  const navigate = useNavigate()
  const location = useLocation()
  const destination = adminReturnTo(location.search)

  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const passwordIssue = next ? passwordProblem(next) : undefined
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [submitting, setSubmitting] = useState(false)

  const forced = Boolean(user?.mustChangePassword) && config?.mode === 'standalone'

  if (!ready) return <div className="boot-screen"><Spinner size={20} /></div>
  if (!user) return <Navigate to={`/login${location.search}`} replace />
  if (config?.mode === 'external') return <Navigate to={destination} replace />

  const onSubmit = async (event: SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!validateFields(event.currentTarget)) return

    setError(null)
    setFields({})
    setSubmitting(true)
    try {
      await api.changePassword(current, next)
      // The API keeps serving this session — it is the mark on the account that
      // was cleared, not the cookie — so the console has to refetch to see that
      // and to be let past the guard that sent it here.
      await refresh()
      navigate(destination, { replace: true })
    } catch (err) {
      if (err instanceof ApiError) {
        setError(errorText(err))
        setFields(fieldText(err))
      } else {
        setError(t('error.internal'))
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
          <h1 className="auth-title">{t('password.title')}</h1>
          <p className="auth-subtitle">
            {forced ? t('password.mustChange') : t('password.subtitle')}
          </p>
        </header>

        {error ? (
          <div className="alert alert-error auth-alert" role="alert">
            <AlertIcon size={15} />
            <span>{error}</span>
          </div>
        ) : null}

        <form className="auth-form" onSubmit={onSubmit} noValidate>
          <Field label={t('password.current')} htmlFor="current-password" error={fields.currentPassword}>
            <Input
              id="current-password"
              type="password"
              autoComplete="current-password"
              value={current}
              invalid={Boolean(fields.currentPassword)}
              onChange={(event) => { setCurrent(event.target.value); setFields((old) => ({ ...old, currentPassword: '' })) }}
              required
            />
          </Field>

          <Field
            label={t('password.new')}
            htmlFor="new-password"
            help={t('password.hint')}
            error={fields.newPassword ?? fields.password}
            validation={passwordIssue ? t(passwordIssue) : undefined}
          >
            <Input
              id="new-password"
              type="password"
              autoComplete="new-password"
              value={next}
              invalid={Boolean(fields.newPassword)}
              onChange={(event) => setNext(event.target.value)}
              required
            />
          </Field>

          <Field label={t('password.confirm')} htmlFor="confirm-password" error={fields.confirm} validation={confirm && confirm !== next ? t('password.mismatch') : undefined}>
            <Input
              id="confirm-password"
              type="password"
              autoComplete="new-password"
              value={confirm}
              invalid={Boolean(fields.confirm)}
              onChange={(event) => setConfirm(event.target.value)}
              required
            />
          </Field>

          <Button type="submit" variant="primary" loading={submitting} className="btn-block">
            {t('password.submit')}
          </Button>
          {!forced ? <Link className="link-quiet" to={destination} replace>{t('common.cancel')}</Link> : null}
        </form>
      </div>
    </div>
  )
}
