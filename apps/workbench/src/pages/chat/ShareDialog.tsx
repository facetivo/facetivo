import { useState } from 'react'
import { api } from '@console/lib/api'
import type { ChatMessage } from '@console/types'
import { useI18n } from '@console/i18n'
import { Button, Modal } from '@console/components/ui'

// How long, and whether the SQL goes with it. Asked once the messages are already chosen, because
// these are decisions about the link, not about the thread: the thread is behind a scrim now, and
// nothing here needs to be ticked.
export function ShareDialog({ conversationId, messages, sqlBlocks = 0, onClose }: {
  conversationId: string
  /** The messages the chosen halves contain, before anything the link will not carry is dropped. */
  messages: ChatMessage[]
  /** Fenced SQL blocks inside those messages: prose, not a tool payload, so only worth saying. */
  sqlBlocks?: number
  onClose: () => void
}) {
  const { t } = useI18n()
  const [days, setDays] = useState(7)
  const [includeTools, setIncludeTools] = useState(false)
  const [includeImages, setIncludeImages] = useState(false)
  const [link, setLink] = useState('')
  const [token, setToken] = useState('')
  const [publishing, setPublishing] = useState(false)
  const [copied, setCopied] = useState(false)
  const [failure, setFailure] = useState('')

  // What actually goes into the link: a reasoning trace is never published, a tool result only when
  // this switch says so. The count below is that number, not the selection's raw size — a link that
  // says five and carries three is the kind of thing nobody trusts twice.
  const carried = messages.filter((one) => one.role !== 'reasoning' && one.role !== 'tool_call' &&
    (one.role !== 'tool_result' || includeTools)).map((one) => one.id)

  const publish = async () => {
    setPublishing(true)
    setFailure('')
    try {
      const { share } = await api.createConversationShare(conversationId, {
        messageIds: carried, includeTools, includeImages, expiresInDays: days,
      })
      setLink(`${window.location.origin}/shared/${share.token}`)
      setToken(share.token)
    } catch {
      setFailure(t('shared.publishFailed'))
    } finally {
      setPublishing(false)
    }
  }

  // What the link was made with, said once: the count, the term, and the two things that travelled
  // with it. Expired and revoked both end it, so the date is the one fact worth keeping on screen.
  const expires = link ? new Date(Date.now() + days * 86400000).toISOString().slice(0, 10) : ''
  const summary = [
    t(carried.length === 1 ? 'shared.oneMessage' : 'shared.manyMessages', { count: carried.length }),
    t(days === 30 ? 'shared.termMonth' : 'shared.termWeek'),
    t('shared.expiresOn', { date: expires }),
    includeTools ? t('shared.withTools') : t('shared.withoutTools'),
    includeImages ? t('shared.withPictures') : null,
  ].filter(Boolean).join(' · ')

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(link)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1400)
    } catch { /* the field can be selected by hand */ }
  }

  return (
    <Modal open onClose={onClose} size="sm" title={t('shared.title')} footer={
      link ? <>
        <Button variant="ghost" onClick={() => void api.revokeConversationShare(token).then(() => {
          setLink('')
          setToken('')
        })}>{t('shared.revoke')}</Button>
        <Button variant="ghost" onClick={() => void copy()}>{copied ? t('shared.copied') : t('shared.copy')}</Button>
        <Button variant="primary" onClick={onClose}>{t('shared.done')}</Button>
      </> : <>
        <Button variant="ghost" onClick={onClose}>{t('shared.cancel')}</Button>
        <Button variant="primary" loading={publishing} disabled={publishing} onClick={() => void publish()}>
          {t('shared.publish')}
        </Button>
      </>
    }>
      <div className="wb-share-dialog-body">
        {link ? <>
          {/* Once the link exists its terms are fixed, so what is left on screen is a description of
              them — a select and two switches would suggest they can still be changed. */}
          <span className="wb-share-count">{t('shared.ready')}</span>
          <span className="wb-field-hint">{summary}</span>
          <input className="wb-search-input" value={link} readOnly aria-label={t('shared.link')}
            onFocus={(event) => event.currentTarget.select()} />
        </> : <>
          <span className="wb-field-hint">
            {t(carried.length === 1 ? 'shared.chosenOne' : 'shared.chosenOther', { count: carried.length })}
          </span>
          <label className="wb-share-term">
            <span className="wb-field-label">{t('shared.term')}</span>
            <select className="wb-role-select" value={days} onChange={(event) => setDays(Number(event.target.value))}>
              <option value={7}>{t('shared.termWeek')}</option>
              <option value={30}>{t('shared.termMonth')}</option>
            </select>
          </label>
          <label className="wb-checkbox">
            <input type="checkbox" checked={includeTools} onChange={(event) => setIncludeTools(event.target.checked)} />
            <span>{t('shared.includeTools')}</span>
          </label>
          <span className="wb-field-hint">{t('shared.includeToolsHint')}</span>
          {sqlBlocks > 0 ? <span className="wb-field-hint wb-share-warn">
            {t(sqlBlocks === 1 ? 'shared.sqlInTextOne' : 'shared.sqlInTextOther', { count: sqlBlocks })}
          </span> : null}
          <label className="wb-checkbox">
            <input type="checkbox" checked={includeImages} onChange={(event) => setIncludeImages(event.target.checked)} />
            <span>{t('shared.includeImages')}</span>
          </label>
          <span className="wb-field-hint">{t('shared.includeImagesHint')}</span>
        </>}
        {failure ? <span className="wb-settings-error" role="alert">{failure}</span> : null}
      </div>
    </Modal>
  )
}
