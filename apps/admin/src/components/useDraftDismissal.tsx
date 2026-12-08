import { useEffect, useRef, useState } from 'react'
import { Button, Modal } from '@console/components/ui'
import { useI18n } from '@console/i18n'

export function useDraftDismissal(dirty: boolean, busy: boolean, onClose: () => void) {
  const { t } = useI18n()
  const [confirming, setConfirming] = useState(false)
  const keepEditing = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const requestClose = () => {
    if (busy) return
    if (dirty) setConfirming(true)
    else onClose()
  }

  const confirmation = <Modal open={confirming} size="sm" title={t('common.discardChangesTitle')}
    onClose={() => setConfirming(false)} initialFocusRef={keepEditing}
    footer={<>
      <Button ref={keepEditing} onClick={() => setConfirming(false)}>{t('common.keepEditing')}</Button>
      <Button variant="danger" onClick={() => { setConfirming(false); onClose() }}>{t('common.discard')}</Button>
    </>}>
    <p>{t('common.discardChangesHint')}</p>
  </Modal>

  return { requestClose, confirmation }
}
