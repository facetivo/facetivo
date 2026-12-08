import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import type { ChatMessage } from '@console/types'
import { useI18n } from '@console/i18n'
import { Button, Modal, Spinner } from '@console/components/ui'
import './share-dialog.css'

export function ShareDialog({ conversationId, scope, messages, sqlBlocks = 0, onClose, onSelectMessages }: {
  conversationId: string; scope: string; messages: ChatMessage[]; sqlBlocks?: number; onClose: (published: boolean) => void
  onSelectMessages?: () => void
}) {
  const { t, date, errorText } = useI18n()
  const client = useQueryClient()
  const key = ['conversation-shares', conversationId, scope]
  const shares = useQuery({ queryKey: key, queryFn: () => api.conversationShares(conversationId) })
  const [days, setDays] = useState(7)
  const [includeTools, setIncludeTools] = useState(false)
  const [includeImages, setIncludeImages] = useState(false)
  const [published, setPublished] = useState<{ token: string; expiresAt: string; summary: string } | null>(null)
  const [publishing, setPublishing] = useState(false)
  const publishingRef = useRef(false)
  const revokingRef = useRef(false)
  const [revoking, setRevoking] = useState(false)
  const [revokeToken, setRevokeToken] = useState<string | null>(null)
  const [revokeFailure, setRevokeFailure] = useState('')
  const [copied, setCopied] = useState(false)
  const [failure, setFailure] = useState('')
  const mounted = useRef(true)
  const copyTimer = useRef(0)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false; window.clearTimeout(copyTimer.current) }
  }, [])
  const linkOf = (token: string) => `${window.location.origin}/shared/${encodeURIComponent(token)}`
  const carried = messages.filter((one) => one.role !== 'reasoning' && one.role !== 'tool_call' &&
    (one.role !== 'tool_result' || includeTools)).map((one) => one.id)
  const publish = async () => {
    if (publishingRef.current || !carried.length) return
    publishingRef.current = true
    setPublishing(true)
    setFailure('')
    try {
      const { share } = await api.createConversationShare(conversationId, {
        messageIds: carried, includeTools, includeImages, expiresInDays: days,
      })
      void client.invalidateQueries({ queryKey: key })
      if (!mounted.current) return
      const summary = [
        t(share.items.length === 1 ? 'shared.oneMessage' : 'shared.manyMessages', { count: share.items.length }),
        t('shared.expiresOn', { date: date(share.expiresAt) }),
        t(includeTools ? 'shared.withTools' : 'shared.withoutTools'),
        includeImages ? t('shared.withPictures') : null,
      ].filter(Boolean).join(' · ')
      setPublished({ token: share.token, expiresAt: share.expiresAt, summary })
    } catch (error) { if (mounted.current) setFailure(errorText(error)) }
    finally { publishingRef.current = false; if (mounted.current) setPublishing(false) }
  }
  const requestRevoke = (token: string) => {
    setRevokeToken(token)
    setRevokeFailure('')
  }
  const revoke = async () => {
    if (!revokeToken || revokingRef.current) return
    const token = revokeToken
    revokingRef.current = true
    setRevoking(true)
    setRevokeFailure('')
    try {
      await api.revokeConversationShare(token)
      client.setQueryData<Awaited<ReturnType<typeof api.conversationShares>>>(key,
        (previous) => previous ? { shares: previous.shares.filter((one) => one.token !== token) } : previous)
      if (mounted.current) {
        setPublished((previous) => previous?.token === token ? null : previous)
        setRevokeToken(null)
      }
    } catch (error) { if (mounted.current) setRevokeFailure(errorText(error)) }
    finally {
      revokingRef.current = false
      if (mounted.current) setRevoking(false)
    }
  }
  const copy = async (token: string) => {
    try {
      await navigator.clipboard.writeText(linkOf(token))
      if (!mounted.current) return
      setCopied(true)
      window.clearTimeout(copyTimer.current)
      copyTimer.current = window.setTimeout(() => setCopied(false), 1400)
    } catch (error) { if (mounted.current) setFailure(errorText(error)) }
  }
  const close = () => { if (!publishingRef.current && !revokeToken) onClose(Boolean(published)) }
  const closeRevoke = () => { if (!revokingRef.current) setRevokeToken(null) }
  return <><Modal open onClose={close} size="sm" title={t('shared.title')} footer={published ? <>
    <Button variant="ghost" onClick={() => requestRevoke(published.token)}>{t('shared.revoke')}</Button>
    <Button variant="ghost" onClick={() => void copy(published.token)}>{copied ? t('shared.copied') : t('shared.copy')}</Button>
    <Button variant="primary" onClick={close}>{t('shared.done')}</Button>
  </> : <>
    <Button variant="ghost" disabled={publishing} onClick={close}>{t('shared.cancel')}</Button>
    {messages.length ? <Button variant="primary" loading={publishing} disabled={publishing || carried.length === 0}
      onClick={() => void publish()}>{t('shared.publish')}</Button> : onSelectMessages ? <Button variant="primary"
      onClick={onSelectMessages}>{t('shared.chooseMessages')}</Button> : null}
  </>}>
    <div className="wb-share-dialog-body">
      {published ? <>
        <span className="wb-share-count">{t('shared.ready')}</span>
        <span className="wb-field-hint">{published.summary}</span>
        <input className="wb-search-input" value={linkOf(published.token)} readOnly aria-label={t('shared.link')}
          onFocus={(event) => event.currentTarget.select()} />
      </> : messages.length ? <>
        <span className="wb-field-hint">{t(carried.length === 1 ? 'shared.chosenOne' : 'shared.chosenOther', { count: carried.length })}</span>
        <label className="wb-share-term">
          <span className="wb-field-label">{t('shared.term')}</span>
          <select className="wb-role-select" disabled={publishing} value={days} onChange={(event) => setDays(Number(event.target.value))}>
            <option value={7}>{t('shared.termWeek')}</option><option value={30}>{t('shared.termMonth')}</option>
          </select>
        </label>
        <label className="wb-checkbox"><input type="checkbox" disabled={publishing} checked={includeTools}
          onChange={(event) => setIncludeTools(event.target.checked)} /><span>{t('shared.includeTools')}</span></label>
        <span className="wb-field-hint">{t('shared.includeToolsHint')}</span>
        {sqlBlocks > 0 ? <span className="wb-field-hint wb-share-warn">{t(sqlBlocks === 1 ? 'shared.sqlInTextOne' : 'shared.sqlInTextOther', { count: sqlBlocks })}</span> : null}
        <label className="wb-checkbox"><input type="checkbox" disabled={publishing} checked={includeImages}
          onChange={(event) => setIncludeImages(event.target.checked)} /><span>{t('shared.includeImages')}</span></label>
        <span className="wb-field-hint">{t('shared.includeImagesHint')}</span>
      </> : null}
      {messages.some((one) => /^\s*(?:`{3,}|~{3,})\s*chart\b/m.test(one.content))
        ? <p className="wb-field-hint">{t('shared.chartSnapshotUnavailable')}</p> : null}
      <h2 className="wb-field-label">{t('shared.existingLinks')}</h2>
      {shares.isPending ? <div role="status"><Spinner /></div> : shares.isError ? <div className="wb-share-load-error" role="alert">{errorText(shares.error)}
        <Button size="sm" onClick={() => void shares.refetch()}>{t('workbench.loadRetry')}</Button></div>
        : shares.data.shares.length ? <ul className="wb-published-links">{shares.data.shares.map((one) => <li key={one.token}>
          <div className="wb-published-link-heading">
            {one.title ? <strong>{one.title}</strong> : null}
            <time className="wb-field-hint" dateTime={one.expiresAt}>{t('shared.expiresOn', { date: date(one.expiresAt) })}</time>
          </div>
          <div className="wb-published-link-controls">
            <input className="wb-search-input" readOnly value={linkOf(one.token)} aria-label={`${t('shared.link')} ${one.title}`}
              onFocus={(event) => event.currentTarget.select()} />
            <Button variant="ghost" disabled={publishing} onClick={() => requestRevoke(one.token)}>{t('shared.revoke')}</Button>
          </div>
        </li>)}</ul> : <p className="wb-field-hint">{t('shared.noLinks')}</p>}
      {failure ? <span className="wb-settings-error" role="alert">{failure}</span> : null}
    </div>
  </Modal>
  {revokeToken ? <Modal open onClose={closeRevoke} size="sm" title={t('shared.revokeTitle')} footer={<>
    <Button variant="ghost" disabled={revoking} onClick={closeRevoke}>{t('shared.cancel')}</Button>
    <Button variant="danger" loading={revoking} onClick={() => void revoke()}>{t('shared.revoke')}</Button>
  </>}>
    <p>{t('shared.revokeHint')}</p>
    {revokeFailure ? <p className="field-error" role="alert">{revokeFailure}</p> : null}
  </Modal> : null}</>
}
