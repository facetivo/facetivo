import { useState, type ReactNode } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Button, Modal, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { AssetVersionPage, AssetVersionSummary } from '@console/types'
import './version-history.css'

export default function VersionHistory<Summary extends AssetVersionSummary, Detail extends Summary>({
  kind, id, currentVersion, canRestore, blockedByDraft, titleOf, listVersions, getVersion, onClose, onRefresh,
  onRestore, source, renderPreview, sourceLabel,
}: {
  kind: 'document' | 'dashboard'
  id: string
  currentVersion: number
  canRestore: boolean
  blockedByDraft: boolean
  titleOf: (version: Summary) => string
  listVersions: (before?: number) => Promise<AssetVersionPage<Summary>>
  getVersion: (version: number) => Promise<{ version: Detail }>
  onClose: () => void
  onRefresh: () => Promise<unknown>
  onRestore: (version: number, expectedVersion: number) => Promise<void>
  source: (version: Detail) => string
  renderPreview: (version: Detail) => ReactNode
  sourceLabel: 'history.source' | 'history.configuration'
}) {
  const { t, dateTime, errorText } = useI18n()
  const { user } = useAuth()
  const [selection, setSelection] = useState<number>()
  const [showSource, setShowSource] = useState(false)
  const [confirming, setConfirming] = useState<number>()
  const [restoring, setRestoring] = useState(false)
  const [problem, setProblem] = useState('')
  const list = useInfiniteQuery({
    queryKey: ['asset-versions', user?.id, kind, id],
    queryFn: ({ pageParam }) => listVersions(pageParam),
    initialPageParam: undefined as number | undefined,
    getNextPageParam: (page) => page.nextBefore || undefined,
    refetchOnWindowFocus: false,
    gcTime: 0,
  })
  const items = list.data?.pages.flatMap((page) => page.items) ?? []
  const headVersion = list.data?.pages[0]?.currentVersion
  const latestVersion = items[0]?.version
  const selected = items.find((item) => item.version === selection) ?? items[0]
  const selectedVersion = selected?.version
  const detail = useQuery({
    queryKey: ['asset-version', user?.id, kind, id, selectedVersion],
    queryFn: () => getVersion(selectedVersion!),
    enabled: selectedVersion !== undefined,
    refetchOnWindowFocus: false,
    gcTime: 0,
    staleTime: Infinity,
  })
  const snapshot = detail.data?.version
  const stale = headVersion !== undefined && headVersion !== currentVersion
  const allowRestore = snapshot && snapshot.version !== latestVersion && !stale && canRestore && !blockedByDraft
  const refresh = async () => {
    setConfirming(undefined)
    await Promise.allSettled([onRefresh(), list.refetch()])
  }
  const restore = async () => {
    if (!allowRestore || confirming !== currentVersion || restoring) return
    setRestoring(true)
    setProblem('')
    try {
      await onRestore(snapshot.version, confirming)
      onClose()
    } catch (error) {
      setProblem(errorText(error))
      setConfirming(undefined)
      if (error instanceof ApiError && error.status === 409) await refresh()
    } finally {
      setRestoring(false)
    }
  }

  return <Modal open title={t('history.title')} size="xl" busy={restoring} onClose={onClose}
    footer={<div className="wb-version-history-footer">
      <div className="wb-version-history-feedback">
        {problem ? <p className="field-error" role="alert">{problem}</p> : null}
        {stale ? <p role="status">{t('history.staleHint')} <Button size="sm" variant="ghost" onClick={() => void refresh()}>{t('common.refresh')}</Button></p> : null}
        {!stale && blockedByDraft ? <p>{t('history.draftHint')}</p> : null}
        {confirming !== undefined && allowRestore ? <>
          <strong>{t('history.confirmRestore', { version: snapshot.version })}</strong>
          <p>{t('history.confirmHint')}</p>
        </> : null}
      </div>
      <div className="wb-version-history-actions">
        {confirming !== undefined ? <>
          <Button disabled={restoring} variant="secondary" onClick={() => setConfirming(undefined)}>{t('common.cancel')}</Button>
          <Button loading={restoring} disabled={!allowRestore || confirming !== currentVersion} onClick={() => void restore()}>{t('history.restore')}</Button>
        </> : <>
          <Button variant="secondary" onClick={onClose}>{t('common.close')}</Button>
          {canRestore ? <Button disabled={!allowRestore} onClick={() => setConfirming(currentVersion)}>{t('history.restore')}</Button> : null}
        </>}
      </div>
    </div>}>
    {list.isPending ? <p className="wb-version-history-status" role="status"><Spinner />{t('history.loading')}</p> :
      list.isError && !items.length ? <p className="wb-version-history-status field-error" role="alert">
        {errorText(list.error)} <Button size="sm" onClick={() => void list.refetch()}>{t('common.retry')}</Button>
      </p> : items.length === 0 ? <p className="wb-version-history-status">{t('history.empty')}</p> :
        <div className="wb-version-history">
          <div className="wb-version-history-list" role="group" aria-label={t('history.title')}>
            {items.map((item) => <button key={item.version} type="button" className="wb-version-history-item"
              disabled={restoring} aria-pressed={item.version === selectedVersion}
              onClick={() => { setSelection(item.version); setConfirming(undefined); setProblem('') }}>
              <span className="wb-version-history-item-head">
                <strong>{t('history.version', { version: item.version })}</strong>
                {item.version === latestVersion ? <span className="wb-version-history-current">{t('history.current')}</span> : null}
              </span>
              <span className="wb-version-history-item-title" title={titleOf(item)}>{titleOf(item)}</span>
              <span className="wb-version-history-item-meta">
                <time dateTime={item.createdAt}>{dateTime(item.createdAt)}</time>
                {item.createdBy && item.createdBy === user?.id ? ` · ${t('history.you')}` : item.createdByName ? ` · ${item.createdByName}` : null}
              </span>
              {item.restoredFromVersion ? <span className="wb-version-history-lineage">{t('history.restoredFrom', { version: item.restoredFromVersion })}</span> : null}
            </button>)}
            {list.isFetchNextPageError ? <p role="alert" className="field-error">{errorText(list.error)}</p> : null}
            {list.hasNextPage ? <Button size="sm" variant="ghost" loading={list.isFetchingNextPage} disabled={restoring}
              onClick={() => void list.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
          </div>
          <div className="wb-version-history-preview" key={selectedVersion}>
            <header className="wb-version-history-preview-head">
              <div>
                <h3>{titleOf(selected!)}</h3>
                <time dateTime={selected?.createdAt}>{dateTime(selected?.createdAt ?? null)}</time>
              </div>
              <div className="wb-version-history-views" role="group" aria-label={t('history.preview')}>
                <Button size="sm" variant={showSource ? 'ghost' : 'secondary'} aria-pressed={!showSource} onClick={() => setShowSource(false)}>{t('history.preview')}</Button>
                <Button size="sm" variant={showSource ? 'secondary' : 'ghost'} aria-pressed={showSource} onClick={() => setShowSource(true)}>{t(sourceLabel)}</Button>
              </div>
            </header>
            {detail.isError ? <p role="alert" className="wb-version-history-status field-error">{errorText(detail.error)}
              <Button size="sm" onClick={() => void detail.refetch()}>{t('common.retry')}</Button></p> : snapshot ?
              <div className="wb-version-history-content">
                {showSource ? <pre>{source(snapshot)}</pre> : renderPreview(snapshot)}
              </div> : <p role="status" className="wb-version-history-status"><Spinner />{t('history.loadingPreview')}</p>}
          </div>
        </div>}
  </Modal>
}
