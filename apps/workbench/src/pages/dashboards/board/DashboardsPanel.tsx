import { useId, useState, type CSSProperties, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Link, useLocation } from 'react-router-dom'
import { ChevronDownIcon, ChevronRightIcon, DashboardIcon, FolderIcon, PlusIcon } from '@console/components/icons'
import { Button, EmptyState, Field, Input, Menu, Modal, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useToast } from '@console/state/toast'
import type { DashboardFolder, DashboardSummary } from '@console/types'
import LoadMore from '../../../components/LoadMore'
import { DirectoryToolbar } from '../../../components/ResourceDirectory'

/**
 * Where dashboards are, as a tree: folders may hold folders, dashboards sit at the leaves.
 *
 * A folder is a place, not a document — it has no body — so the depth belongs here and not on the
 * dashboards. Dragging a dashboard onto a folder puts it there; onto the blank space below, back at the
 * top. Its body and its version are untouched either way: where a thing is listed is not what it is.
 */
export default function DashboardsPanel({
  readOnly,
  items,
  search,
  onSearch,
  query,
  folders,
  loading,
  error,
  onRetry,
  createSlot,
  fetching,
  hasMore,
  onLoadMore,
  activeId,
  href,
  onNew,
  onNewFolder,
  onDeleteFolder,
  onMove,
}: {
  readOnly: boolean
  items: DashboardSummary[]
  search: string
  onSearch: (value: string) => void
  query: string
  folders: DashboardFolder[]
  loading: boolean
  error?: unknown
  onRetry: () => void
  createSlot: HTMLElement | null
  fetching: boolean
  hasMore: boolean
  onLoadMore: () => void
  activeId: string | null
  href: (id: string) => string
  onNew: (folderId: string | null) => Promise<void>
  onNewFolder: (name: string, parentId: string | null) => Promise<void>
  onDeleteFolder: (id: string) => Promise<void>
  onMove: (id: string, folderId: string | null) => Promise<void>
}) {
  const { t, locale, errorText } = useI18n()
  const location = useLocation()
  const index = activeId === null
  const filtered = query !== ''
  const canMove = !readOnly && !filtered
  const directoryId = useId()
  const { push } = useToast()
  const [folderState, setFolderState] = useState<Record<string, { open: boolean; dashboard: string | null }>>({})
  const [searchClosed, setSearchClosed] = useState<{ query: string; folders: Set<string> }>()
  const [naming, setNaming] = useState<{ parentId: string | null } | null>(null)
  const [name, setName] = useState('')
  const [pending, setPending] = useState(false)
  const [problem, setProblem] = useState('')
  const [deleting, setDeleting] = useState<DashboardFolder | null>(null)
  const [moving, setMoving] = useState<{ board: DashboardSummary; folderId: string } | null>(null)
  const run = async (action: () => Promise<void>, errorTitle?: string): Promise<boolean> => {
    if (pending) return false
    setPending(true)
    setProblem('')
    try { await action(); return true }
    catch (error) {
      if (errorTitle) push('error', errorTitle, errorText(error))
      else setProblem(errorText(error))
      return false
    }
    finally { setPending(false) }
  }
  // What is being dragged, and what it is currently over: the second one is drawn, the first is only
  // remembered.
  const [dragging, setDragging] = useState<string | null>(null)
  const [over, setOver] = useState<string | 'top' | null>(null)

  const foldersById = new Map(folders.map((folder) => [folder.id, folder]))
  const eligibleFolders = moving ? folders.filter((folder) => (folder.groupId ?? '') === (moving.board.groupId ?? '')) : []
  const folderPath = (folder: DashboardFolder) => {
    const names = [folder.name]
    const seen = new Set([folder.id])
    let parent = folder.parentId && foldersById.get(folder.parentId)
    while (parent && !seen.has(parent.id)) {
      names.unshift(parent.name)
      seen.add(parent.id)
      parent = parent.parentId && foldersById.get(parent.parentId)
    }
    return names.join(' / ')
  }
  const ancestorsOf = (boards: DashboardSummary[]) => {
    const ancestors = new Set<string>()
    for (const board of boards) {
      let parentId = board.folderId
      while (parentId && !ancestors.has(parentId)) {
        ancestors.add(parentId)
        parentId = foldersById.get(parentId)?.parentId
      }
    }
    return ancestors
  }
  const active = items.find((item) => item.id === activeId)
  const activeFolders = ancestorsOf(active ? [active] : [])
  const matchedFolders = filtered ? ancestorsOf(items) : null

  const setFolderOpen = (id: string, open: boolean) => {
    if (!filtered) {
      setFolderState((current) => ({ ...current, [id]: { open, dashboard: activeId } }))
      return
    }
    setSearchClosed((current) => {
      const closedFolders = new Set(current?.query === query ? current.folders : undefined)
      if (open) closedFolders.delete(id)
      else closedFolders.add(id)
      return { query, folders: closedFolders }
    })
  }

  const dropOn = (folderId: string | null) => {
    if (canMove && dragging && !pending) {
      const board = items.find((one) => one.id === dragging)
      const folder = folderId ? foldersById.get(folderId) : undefined
      if (!folder || (folder.groupId ?? '') === (board?.groupId ?? '')) void run(async () => {
        await onMove(dragging, folderId)
        if (folderId) setFolderOpen(folderId, true)
      })
    }
    setDragging(null)
    setOver(null)
  }

  const row = (one: DashboardSummary, depth: number) => (
    <div
      className={`wb-row wb-directory-entry wb-leaf${one.id === activeId ? ' wb-row-on' : ''}`}
      role="listitem"
      style={{ '--directory-entry-indent': `min(${depth * 14}px, 4rem)` } as CSSProperties}
      key={one.id}
      draggable={canMove}
      onDragStart={() => { if (canMove) setDragging(one.id) }}
      onDragEnd={() => {
        setDragging(null)
        setOver(null)
      }}
    >
      <Link
        to={one.id === activeId ? location.pathname + location.search + location.hash : href(one.id)}
        replace={one.id === activeId}
        state={one.id === activeId ? { ...location.state, workPaneList: undefined } : undefined}
        className="wb-row-main"
        draggable={false}
        aria-current={one.id === activeId ? 'page' : undefined}
        aria-label={one.published === false ? `${one.name} · ${t('dashboards.boardDraftStatus')}` : one.name}
      >
        <span className="wb-row-twist" aria-hidden="true" />
        <DashboardIcon size={15} />
        <span className="wb-row-name wb-leaf-name" title={one.name}>{one.name}</span>
        {index ? (one.published === false ? <span className="wb-directory-entry-meta">{t('dashboards.boardDraftStatus')}</span> :
          <time className="wb-directory-entry-meta" dateTime={one.updatedAt}>{new Date(one.updatedAt).toLocaleDateString(locale)}</time>) : null}
      </Link>
      {!readOnly && folders.length > 0 ? <Menu label={t('dashboards.folderActions', { name: one.name })} triggerClassName="wb-dashboard-folder-action" items={[{
        label: t('dashboards.moveDashboard'),
        icon: <FolderIcon size={15} aria-hidden="true" />,
        disabled: pending,
        onSelect: () => { setProblem(''); setMoving({ board: one, folderId: one.folderId ?? '' }) },
      }]} /> : null}
    </div>
  )

  const branch = (folder: DashboardFolder, depth: number): ReactNode => {
    if (depth > folders.length || (matchedFolders && !matchedFolders.has(folder.id))) return null
    const inside = folders.filter((one) => one.parentId === folder.id)
    const here = items.filter((one) => one.folderId === folder.id)
    const state = folderState[folder.id]
    const browsingOpen = state && (state.open || state.dashboard === activeId) ? state.open : activeFolders.has(folder.id)
    const open = filtered ? !(searchClosed?.query === query && searchClosed.folders.has(folder.id)) : browsingOpen
    const childrenId = `${directoryId}-${folder.id}`
    return (
      <div key={folder.id} role="listitem">
        <div
          className={`wb-row wb-directory-entry wb-fold${canMove && over === folder.id ? ' is-drop' : ''}`}
          role="group"
          style={{ '--directory-entry-indent': `min(${depth * 14}px, 4rem)` } as CSSProperties}
          onDragOver={(event) => {
            if (!canMove || !dragging) return
            // It stops here: the list behind this row would otherwise claim the same drop and take
            // the dashboard back out to the top.
            event.preventDefault()
            event.stopPropagation()
            setOver(folder.id)
          }}
          onDrop={(event) => {
            if (!canMove || !dragging) return
            event.preventDefault()
            event.stopPropagation()
            dropOn(folder.id)
          }}
        >
          <button
            type="button"
            className="wb-row-main"
            aria-expanded={open}
            aria-controls={childrenId}
            onClick={() => setFolderOpen(folder.id, !open)}
          >
            <span className="wb-row-twist" aria-hidden="true">
              {open ? <ChevronDownIcon size={14} /> : <ChevronRightIcon size={14} />}
            </span>
            <FolderIcon size={15} />
            <span className="wb-row-name" title={folder.name}>{folder.name}</span>
          </button>
          {readOnly || filtered ? null : <Menu
            label={t('dashboards.folderActions', { name: folder.name })}
            panelWidth={168}
            items={[
              { label: t('dashboards.new'), onSelect: () => { void run(() => onNew(folder.id)) } },
              { label: t('dashboards.newFolder'), onSelect: () => setNaming({ parentId: folder.id }) },
              {
                label: t('dashboards.menuDelete'),
                tone: 'danger',
                onSelect: () => { setProblem(''); setDeleting(folder) },
              },
            ]}
          />}
        </div>
        <div role="list" id={childrenId} aria-label={folder.name} hidden={!open}>
          {open ? <>
            {inside.map((one) => branch(one, depth + 1))}
            {here.map((one) => row(one, depth + 1))}
          </> : null}
        </div>
      </div>
    )
  }

  const roots = folders.filter((one) => !one.parentId || !foldersById.has(one.parentId))
  const top = items.filter((one) => !one.folderId || !foldersById.has(one.folderId))

  return (
    <div className="resource-directory">
      <DirectoryToolbar value={search} onChange={onSearch} placeholder={t('dashboards.searchPlaceholder')} />
      {!readOnly && createSlot ? createPortal(
        <Menu label={t('dashboards.create')} panelWidth={176}
          trigger={index ? <Button variant="primary" size="sm" loading={pending} icon={<PlusIcon size={16} />}>{t('dashboards.create')}</Button>
            : <Button size="sm" loading={pending} iconLabel={t('dashboards.create')} icon={<PlusIcon size={16} />} />}
          items={[
            { label: t('dashboards.new'), onSelect: () => { void run(() => onNew(null), t('dashboards.new')) } },
            { label: t('dashboards.newFolder'), onSelect: () => { setProblem(''); setNaming({ parentId: null }) } },
          ]} />,
        createSlot
      ) : null}
      {!readOnly && pending ? <p className="field-hint" role="status">{t('dashboards.saving')}</p> : null}
      {!readOnly && problem && !naming && !deleting && !moving ? <p className="field-error" role="alert">{problem}</p> : null}
      {error ? <div className="wb-dashboard-directory-notice" role="alert">
        <p>{errorText(error)}</p><Button size="sm" onClick={onRetry}>{t('common.retry')}</Button>
      </div> : null}
      {loading ? (
        <div className="panel-loading" role="status">
          <Spinner />
        </div>
      ) : !items.length && (!folders.length || filtered) ? !error && (
        <EmptyState title={t(filtered ? 'common.nothingMatches' : 'dashboards.emptyTitle')}
          description={filtered ? t('dashboards.emptyFilteredHint') : readOnly ? '' : t('dashboards.emptyHint')}
          action={filtered ? <Button size="sm" onClick={() => onSearch('')}>{t('common.clearFilters')}</Button> : undefined} />
      ) : (
        <div
          className={`wb-pane-scroll wb-directory-scroll wb-tree${canMove && over === 'top' ? ' is-drop' : ''}`}
          role="list"
          aria-label={t('dashboards.title')}
          onDragOver={(event) => {
            if (!canMove || !dragging) return
            event.preventDefault()
            setOver('top')
          }}
          onDrop={(event) => {
            if (!canMove || !dragging) return
            event.preventDefault()
            dropOn(null)
          }}
        >
          {roots.map((one) => branch(one, 0))}
          {top.map((one) => row(one, 0))}
          {hasMore ? <>
            <LoadMore fetching={fetching} onReach={onLoadMore} />
            <Button size="sm" disabled={fetching} onClick={onLoadMore}>{t('common.loadMore')}</Button>
          </> : null}
        </div>
      )}

      <Modal open={!readOnly && moving !== null} busy={pending} title={t('dashboards.moveDashboard')} description={moving?.board.name}
        onClose={() => setMoving(null)} footer={<>
          <Button variant="ghost" disabled={pending} onClick={() => setMoving(null)}>{t('common.cancel')}</Button>
          <Button type="submit" form={`${directoryId}-move`} variant="primary" loading={pending}
            disabled={!moving || moving.folderId === (moving.board.folderId ?? '')}>{t('dashboards.moveAction')}</Button>
        </>}>
        {moving ? <form id={`${directoryId}-move`} onSubmit={async (event) => {
          event.preventDefault()
          const { board, folderId } = moving
          if (folderId === (board.folderId ?? '')) return
          if (await run(() => onMove(board.id, folderId || null))) {
            if (folderId) setFolderOpen(folderId, true)
            setMoving(null)
          }
        }}>
          <Field label={t('dashboards.moveDestination')}>
            <Select name="folderId" value={moving.folderId} disabled={pending} onChange={(event) => {
              setMoving({ ...moving, folderId: event.target.value })
              setProblem('')
            }}>
              <option value="">{t('dashboards.rootFolder')}</option>
              {eligibleFolders.map((folder) => <option key={folder.id} value={folder.id}>{folderPath(folder)}</option>)}
            </Select>
          </Field>
          {problem ? <p className="field-error" role="alert">{problem}</p> : null}
        </form> : null}
      </Modal>
      <Modal
        open={!readOnly && naming !== null}
        onClose={() => { if (!pending) setNaming(null) }}
        title={t('dashboards.newFolder')}
        footer={
          <>
            <Button variant="ghost" disabled={pending} onClick={() => setNaming(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              disabled={pending || name.trim() === ''}
              onClick={async () => {
                if (naming && await run(() => onNewFolder(name.trim(), naming.parentId))) {
                  if (naming.parentId) setFolderOpen(naming.parentId, true)
                  setName('')
                  setNaming(null)
                }
              }}
            >
              {t('common.save')}
            </Button>
          </>
        }
      >
        <Field label={t('dashboards.folderName')}>
          <Input value={name} maxLength={120} autoFocus onChange={(event) => setName(event.target.value)} />
        </Field>
        {problem ? <p className="field-error" role="alert">{problem}</p> : null}
      </Modal>
      <Modal open={!readOnly && deleting !== null} onClose={() => { if (!pending) setDeleting(null) }}
        title={t('common.delete')} description={deleting?.name}
        footer={<Button variant="danger" disabled={pending} onClick={async () => {
          if (deleting && await run(() => onDeleteFolder(deleting.id))) setDeleting(null)
        }}>{t('common.delete')}</Button>}>
        <p className="field-hint">{t('dashboards.folderDeleteHint')}</p>
        {problem ? <p className="field-error" role="alert">{problem}</p> : null}
      </Modal>
    </div>
  )
}
