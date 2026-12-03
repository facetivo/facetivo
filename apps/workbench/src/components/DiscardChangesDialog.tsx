import { useRef } from 'react'
import { Button, Modal } from '@console/components/ui'
import { useI18n } from '@console/i18n'

export function DiscardChangesDialog({ open, onKeepEditing, onDiscard, destination }: {
  open: boolean
  onKeepEditing: () => void
  onDiscard: () => void
  destination?: string
}) {
  const { t } = useI18n()
  const keepEditing = useRef<HTMLButtonElement>(null)
  return <Modal open={open} size="sm" title={t('common.discardChangesTitle')}
    onClose={onKeepEditing} initialFocusRef={keepEditing}
    footer={<>
      <Button ref={keepEditing} onClick={onKeepEditing}>{t('common.keepEditing')}</Button>
      <Button variant="danger" onClick={onDiscard}>{t('common.discard')}</Button>
    </>}>
    <p>{destination ? t('common.discardChangesDestination', { name: destination }) : t('common.discardChangesHint')}</p>
  </Modal>
}
