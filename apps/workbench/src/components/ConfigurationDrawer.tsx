import { useId, useState, type ReactNode, type RefObject } from 'react'
import { Button, Drawer, Modal, type DrawerSize } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { validateFields } from '@console/lib/validation'
import { DiscardChangesDialog } from './DiscardChangesDialog'

type ConfigurationProps = {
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
}

export function ConfigurationDrawer(props: ConfigurationProps & { size?: DrawerSize }) {
  return <ConfigurationForm {...props} />
}

export function ConfigurationModal(props: ConfigurationProps) {
  return <ConfigurationForm {...props} compact />
}

function ConfigurationForm({
  title, description, help, children, footer, secondaryAction, initialFocusRef, onClose, onSave, canSave = true, busy = false, dirty = false, saveLabel, compact,
  size,
}: ConfigurationProps & { compact?: boolean; size?: DrawerSize }) {
  const { t } = useI18n()
  const formId = useId()
  const [confirming, setConfirming] = useState(false)
  const close = () => {
    if (busy) return
    if (dirty) setConfirming(true)
    else onClose()
  }

  const surface = {
    open: true, title, description, help, busy, initialFocusRef, onClose: close,
    footer: onSave ? <>
      {secondaryAction}
      <Button type="button" variant="ghost" disabled={busy} onClick={close}>{t('common.cancel')}</Button>
      <Button type="submit" form={formId} variant="primary" disabled={!canSave} loading={busy}>
        {saveLabel ?? t('common.saveChanges')}
      </Button>
    </> : footer,
    children: onSave ? <form id={formId} className="dialog-stack" noValidate onSubmit={(event) => {
      event.preventDefault()
      event.stopPropagation()
      if (!busy && canSave && validateFields(event.currentTarget)) onSave()
    }}>{children}</form> : children,
  }

  return <>
    {compact ? <Modal size="sm" {...surface} /> : <Drawer size={size} {...surface} />}
    <DiscardChangesDialog open={confirming} onKeepEditing={() => setConfirming(false)} onDiscard={() => {
      setConfirming(false)
      onClose()
    }} />
  </>
}
