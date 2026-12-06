import { useId, useState } from 'react'
import { ArrowUpRightIcon, KeyIcon } from '@console/components/icons'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { AuthorizationPopupBlocked, requestExternalAuthorization } from '../../external-tools/externalAuthorization'

export function ToolAuthorization({ name, disabled, onStart, onRefresh, onSkip, error }: {
  name: string
  disabled: boolean
  onStart: () => Promise<{ url: string }>
  onRefresh: () => Promise<boolean>
  onSkip: () => void
  error?: string
}) {
  const { t, errorText } = useI18n()
  const heading = useId()
  const [authorizing, setAuthorizing] = useState(false)
  const [failure, setFailure] = useState('')
  const authorize = async () => {
    if (disabled || authorizing) return
    setFailure('')
    setAuthorizing(true)
    try {
      await requestExternalAuthorization(onStart)
      if (!await onRefresh()) setFailure(t('externalTools.authorizationClosed'))
    } catch (problem) {
      setFailure(problem instanceof AuthorizationPopupBlocked ? t('externalTools.popupBlocked') : errorText(problem))
    } finally { setAuthorizing(false) }
  }

  return <div className="wb-option-band" aria-labelledby={heading} role="region">
    <section className="wb-option-list wb-tool-authorization" aria-busy={authorizing}>
      <div className="wb-option-top">
        <h3 id={heading} className="wb-option-head"><KeyIcon size={16} aria-hidden="true" /> {t('externalTools.authorizeHint', { name })}</h3>
      </div>
      {authorizing ? <p className="wb-option-status" role="status">{t('externalTools.authorizing')}</p> : null}
      {failure || error ? <p className="field-error" role="alert">{failure || error}</p> : null}
      <footer className="wb-tool-authorization-actions">
        <Button size="sm" variant="ghost" onClick={onSkip} disabled={disabled || authorizing}>{t('externalTools.authorizationSkip')}</Button>
        <Button size="sm" variant="primary" icon={<ArrowUpRightIcon size={14} />} onClick={() => void authorize()}
          disabled={disabled || authorizing}>{t('externalTools.authorize', { name })}</Button>
      </footer>
    </section>
  </div>
}
