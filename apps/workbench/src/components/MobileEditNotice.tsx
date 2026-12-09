import { useState } from 'react'
import { CopyIcon } from '@console/components/icons'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { copyText } from '../clipboard'
import './mobile-edit-notice.css'

export function MobileEditNotice({ href, description }: { href?: string; description?: string } = {}) {
  const { t } = useI18n()
  const [result, setResult] = useState<'copied' | 'failed'>()
  const copy = async () => {
    const address = href ? new URL(href, window.location.origin).href : window.location.href
    setResult(await copyText(address) ? 'copied' : 'failed')
  }

  return <div className="wb-mobile-edit-notice">
    <p>{description ?? t('workbench.editOnDesktop')}</p>
    <Button size="sm" icon={<CopyIcon size={14} />} onClick={() => void copy()}>{t('workbench.copyEditLink')}</Button>
    <span role="status" className={result === 'failed' ? 'field-error' : 'wb-visually-hidden'}>
      {result === 'failed' ? t('workbench.copyLinkFailed') : result === 'copied' ? t('shared.copied') : ''}
    </span>
  </div>
}
