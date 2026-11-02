import { useState } from 'react'
import { useI18n } from '@console/i18n'
import { Button, Modal } from '@console/components/ui'

// Running a document is a decision, so it is asked as a question rather than stated as a fact.
//
// Two answers, not three: run it now, or say "always" — and "always" needs a scope, because a
// person who has just read a report means that report while a person who trusts a colleague means
// the colleague. So the scope is a second step behind "Always", not a row floating above both
// answers, where it read as a question that also applied to "Run once".
export type RunScope = 'document' | 'writer' | 'space'

export function RunDocumentDialog({
  open,
  scripts,
  changed,
  onRunOnce,
  onRunAlways,
  onDecline,
}: {
  open: boolean
  /** The body carries code, not only styling: the question has to say which one is being asked. */
  scripts: boolean
  /** A previous body of this document was allowed, and this is not that body. */
  changed: boolean
  onRunOnce: () => void
  onRunAlways: (scope: RunScope) => void
  onDecline: () => void
}) {
  const { t } = useI18n()
  const [choosing, setChoosing] = useState(false)

  const body = changed
    ? t('docs.runChanged')
    : scripts
      ? t('docs.scriptsNotice')
      : t('docs.stylesNotice')

  const close = () => {
    setChoosing(false)
    onDecline()
  }

  return (
    <Modal
      open={open}
      onClose={close}
      size="md"
      title={t('docs.runTitle')}
      footer={
        choosing ? (
          <>
            <Button variant="ghost" onClick={() => setChoosing(false)}>
              {t('docs.runBack')}
            </Button>
            <Button variant="primary" onClick={() => onRunAlways('document')}>
              {t('docs.scopeDocument')}
            </Button>
            <Button variant="secondary" onClick={() => onRunAlways('writer')}>
              {t('docs.scopeWriter')}
            </Button>
            <Button variant="secondary" onClick={() => onRunAlways('space')}>
              {t('docs.scopeSpace')}
            </Button>
          </>
        ) : (
          <>
            <Button variant="ghost" onClick={close}>
              {t('docs.runDecline')}
            </Button>
            <Button variant="secondary" onClick={() => setChoosing(true)}>
              {t('docs.runAlways')}
            </Button>
            <Button variant="primary" onClick={onRunOnce}>
              {t('docs.runOnce')}
            </Button>
          </>
        )
      }
    >
      <p className="doc-delete-text">{body}</p>
    </Modal>
  )
}
