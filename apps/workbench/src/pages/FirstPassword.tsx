import { useState } from 'react'
import { Button, Field, Input } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { workbenchApi as api } from '@console/lib/api'
import brandMark from '../brand-mark.svg'

/**
 * The password this account signed in with was typed by somebody else, so the
 * API serves nothing but this until it is replaced. The console sends people to
 * its own page; the workbench has no console behind it, so the form stands where
 * the workbench would be.
 */
export function FirstPasswordPage() {
  const { t, errorText } = useI18n()
  const { refresh } = useAuth()

  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (event: React.SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (next.length < 8) {
      setError(t('password.tooShort'))
      return
    }
    if (next !== confirm) {
      setError(t('password.mismatch'))
      return
    }
    setBusy(true)
    setError('')
    try {
      await api.changePassword(current, next)
      // The session survives the change — it is the mark on the account that
      // clears — so refetching is what lets the workbench through.
      await refresh()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="login-shell">
      <form className="login-card" onSubmit={submit}>
        <h1 className="login-title wb-login-title">
          <img src={brandMark} alt="" width={28} height={28} />Facetivo Workbench
        </h1>
        <p className="login-hint">{t('password.mustChange')}</p>
        <Field label={t('password.current')} htmlFor="current-password">
          <Input
            id="current-password"
            type="password"
            value={current}
            onChange={(event) => setCurrent(event.target.value)}
            autoComplete="current-password"
          />
        </Field>
        <Field label={t('password.new')} htmlFor="new-password" hint={t('password.hint')}>
          <Input
            id="new-password"
            type="password"
            value={next}
            onChange={(event) => setNext(event.target.value)}
            autoComplete="new-password"
          />
        </Field>
        <Field label={t('password.confirm')} htmlFor="confirm-password">
          <Input
            id="confirm-password"
            type="password"
            value={confirm}
            onChange={(event) => setConfirm(event.target.value)}
            autoComplete="new-password"
          />
        </Field>
        {error ? <p className="field-error">{error}</p> : null}
        <Button variant="primary" type="submit" loading={busy} disabled={!current || !next || !confirm}>
          {t('password.submit')}
        </Button>
      </form>
    </div>
  )
}
