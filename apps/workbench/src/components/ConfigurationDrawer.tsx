import { useId, useState, type ReactNode, type RefObject } from 'react'
import { Button, Drawer } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { DiscardChangesDialog } from './DiscardChangesDialog'

export function ConfigurationDrawer({
  title, description, help, children, footer, secondaryAction, initialFocusRef, onClose, onSave, canSave = true, busy = false, dirty = false, saveLabel,
}: {
  title: string
  description?: string
  help?: string
  children: ReactNode
  footer?: ReactNode
  secondaryAction?: ReactNode
  initialFocusRef?: RefObject<HTMLElement | null>
  onClose: () => void
  onSave?: () => void
  canSave?: boolean
  busy?: boolean
  dirty?: boolean
  saveLabel?: string
}) {
  const { t } = useI18n()
  const formId = useId()
  const [confirming, setConfirming] = useState(false)
  const close = () => {
    if (busy) return
    if (dirty) setConfirming(true)
    else onClose()
  }

  return <>
    <Drawer open title={title} description={description} help={help} busy={busy} initialFocusRef={initialFocusRef} onClose={close} footer={onSave ? <>
      {secondaryAction}
      <Button type="button" variant="ghost" disabled={busy} onClick={close}>{t('common.cancel')}</Button>
      <Button type="submit" form={formId} variant="primary" disabled={!canSave} loading={busy}>
        {saveLabel ?? t('common.saveChanges')}
      </Button>
    </> : footer}>
      {onSave ? <form id={formId} className="dialog-stack" onSubmit={(event) => {
        event.preventDefault()
        if (!busy && canSave) onSave()
      }}>{children}</form> : children}
    </Drawer>
    <DiscardChangesDialog open={confirming} onKeepEditing={() => setConfirming(false)} onDiscard={() => {
      setConfirming(false)
      onClose()
    }} />
  </>
}
