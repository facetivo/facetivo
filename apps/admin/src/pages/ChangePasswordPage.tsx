import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import type { SyntheticEvent } from 'react'
import { ApiError, api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { Button, Field, Input } from '@console/components/ui'
import { AlertIcon, BrandMark } from '@console/components/icons'

/**
 * Shown once, right after a sign-in with an issued password. There is no way past
 * it: the seeded credential is single-use, and leaving it in place would mean the
 * password in the deployment notes still opens the console.
 */
export function ChangePasswordPage() {
  const { user, ready, refresh } = useAuth()
  const { t, errorText, fieldText } = useI18n()
  const navigate = useNavigate()

  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [submitting, setSubmitting] = useState(false)

  if (ready && !user) {
    navigate('/login', { replace: true })
    return null
  }

  const onSubmit = async (event: SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
    const local: Record<string, string> = {}
    if (next.length < 8) local.newPassword = t('users.passwordTooShort')
    if (next !== confirm) local.confirm = t('password.mismatch')
    if (Object.keys(local).length > 0) {
      setFields(local)
      return
    }

    setError(null)
    setFields({})
    setSubmitting(true)
    try {
      await api.changePassword({ newPassword: next })
      await refresh()
      navigate('/overview', { replace: true })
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
          <p className="auth-subtitle">{t('password.subtitle')}</p>
        </header>

        {error ? (
          <div className="alert alert-error auth-alert" role="alert">
            <AlertIcon size={15} />
            <span>{error}</span>
          </div>
        ) : null}

        <form className="auth-form" onSubmit={onSubmit} noValidate>
          <Field
            label={t('password.new')}
            htmlFor="new-password"
            hint={t('users.passwordHint')}
            error={fields.newPassword}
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

          <Field label={t('password.confirm')} htmlFor="confirm-password" error={fields.confirm}>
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
        </form>
      </div>
    </div>
  )
}
