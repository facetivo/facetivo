import { passwordProblem, validateFields } from '@console/lib/validation'
import { useState } from 'react'
import { Button, Field, Input } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { workbenchApi as api } from '@console/lib/api'
import { AccountPage } from '../components/AccountPage'

/**
 * The password this account signed in with was typed by somebody else, so the
 * API serves nothing but this until it is replaced. The console sends people to
 * its own page; the workbench has no console behind it, so the form stands where
 * the workbench would be.
 */
export function FirstPasswordPage() {
  const { t, errorText, fieldText } = useI18n()
  const { refresh } = useAuth()

  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const passwordIssue = next ? passwordProblem(next) : undefined
  const [error, setError] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)

  const submit = async (event: React.SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!validateFields(event.currentTarget)) return
    setBusy(true)
    setError('')
    setFields({})
    try {
      await api.changePassword(current, next)
      // The session survives the change — it is the mark on the account that
      // clears — so refetching is what lets the workbench through.
      await refresh()
    } catch (err) {
      const reasons = fieldText(err)
      setFields(reasons)
      if (!reasons.currentPassword && !reasons.password) setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <AccountPage title={t('password.title')} onSubmit={submit}>
      <p className="login-hint">{t('password.mustChange')}</p>
      <Field label={t('password.current')} htmlFor="current-password" error={fields.currentPassword}>
        <Input
          id="current-password"
          type="password" required
          value={current}
          onChange={(event) => setCurrent(event.target.value)}
          autoComplete="current-password"
        />
      </Field>
      <Field label={t('password.new')} htmlFor="new-password" help={t('password.hint')}
        error={fields.password} validation={passwordIssue ? t(passwordIssue) : undefined}>
        <Input
          id="new-password"
          type="password" required
          value={next}
          onChange={(event) => setNext(event.target.value)}
          autoComplete="new-password"
        />
      </Field>
      <Field label={t('password.confirm')} htmlFor="confirm-password" validation={confirm && confirm !== next ? t('password.mismatch') : undefined}>
        <Input
          id="confirm-password"
          type="password" required
          value={confirm}
          onChange={(event) => setConfirm(event.target.value)}
          autoComplete="new-password"
        />
      </Field>
      {error ? <p className="field-error" role="alert">{error}</p> : null}
      <Button variant="primary" type="submit" loading={busy} >
        {t('password.submit')}
      </Button>
    </AccountPage>
  )
}
