import { Fragment, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { ChevronDownIcon, DashboardIcon, FolderIcon, MoreIcon, PlusIcon } from '@console/components/icons'
import { Button, EmptyState, Field, Input, Menu, Modal, Spinner } from '@console/components/ui'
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
  items,
  total,
  search,
  onSearch,
  filtered,
  folders,
  loading,
  error,
  createSlot,
  fetching,
  hasMore,
  onLoadMore,
  activeId,
  onSelect,
  onNew,
  onNewFolder,
  onDeleteFolder,
  onMove,
}: {
  items: DashboardSummary[]
  /** How many the reader may open, arrived or not: folders are their own count. */
  total: number
  search: string
  onSearch: (value: string) => void
  filtered: boolean
  folders: DashboardFolder[]
  loading: boolean
  error?: unknown
  createSlot: HTMLElement | null
  fetching: boolean
  hasMore: boolean
  onLoadMore: () => void
  activeId: string | null
  onSelect: (id: string) => void
  onNew: (folderId: string | null) => Promise<void>
  onNewFolder: (name: string, parentId: string | null) => Promise<void>
  onDeleteFolder: (id: string) => Promise<void>
  onMove: (id: string, folderId: string | null) => Promise<void>
}) {
  const { t, locale, errorText } = useI18n()
  const index = activeId === null
  const { push } = useToast()
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [naming, setNaming] = useState<{ parentId: string | null } | null>(null)
  const [name, setName] = useState('')
  const [pending, setPending] = useState(false)
  const [problem, setProblem] = useState('')
  const [deleting, setDeleting] = useState<DashboardFolder | null>(null)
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

  const toggle = (id: string) =>
    setExpanded((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  const dropOn = (folderId: string | null) => {
    if (dragging && !pending) {
      const board = items.find((one) => one.id === dragging)
      const folder = folders.find((one) => one.id === folderId)
      if (!folder || (folder.groupId ?? '') === (board?.groupId ?? '')) void run(() => onMove(dragging, folderId))
    }
    setDragging(null)
    setOver(null)
  }

  const row = (one: DashboardSummary, depth: number) => (
    <div
      className={`access-row wb-leaf${one.id === activeId ? ' is-active' : ''}`}
      role="listitem"
      key={one.id}
      draggable
      onDragStart={() => setDragging(one.id)}
      onDragEnd={() => {
        setDragging(null)
        setOver(null)
      }}
    >
      <button
        type="button"
        className="access-row-main"
        aria-current={one.id === activeId ? 'page' : undefined}
        style={{ paddingLeft: `${0.75 + depth * 0.875}rem` }}
        onClick={() => onSelect(one.id)}
      >
        <span className="access-row-name">
          {/* Where a branch has its chevron: without it, a dashboard sits 18px left of a folder at
              the same depth. */}
          <span className="wb-fold-mark is-empty" />
          <DashboardIcon size={14} className="wb-row-icon" />
          <span className="wb-leaf-name" title={one.name}>{one.name}</span>
        </span>
        {index ? <>
          <span className="wb-board-panel-count">{t('dashboards.panelCount', { count: one.panelCount })}</span>
          <time dateTime={one.updatedAt} title={one.updatedAt}>{new Date(one.updatedAt).toLocaleDateString(locale)}</time>
        </> : null}
      </button>
    </div>
  )

  const branch = (folder: DashboardFolder, depth: number): ReactNode => {
    if (depth > folders.length) return null
    const inside = folders.filter((one) => one.parentId === folder.id)
    const here = items.filter((one) => one.folderId === folder.id)
    const open = expanded.has(folder.id)
    const empty = inside.length === 0 && here.length === 0
    return (
      <Fragment key={folder.id}>
        <div
          className={`access-row wb-fold${over === folder.id ? ' is-drop' : ''}`}
          role="listitem"
          onDragOver={(event) => {
            // It stops here: the list behind this row would otherwise claim the same drop and take
            // the dashboard back out to the top.
            event.preventDefault()
            event.stopPropagation()
            setOver(folder.id)
          }}
          onDrop={(event) => {
            event.preventDefault()
            event.stopPropagation()
            dropOn(folder.id)
          }}
        >
          <button
            type="button"
            className="wb-fold-toggle"
            style={{ paddingLeft: `${0.75 + depth * 0.875}rem` }}
            aria-expanded={open}
            onClick={() => toggle(folder.id)}
          >
            <span className={`wb-fold-mark${open ? '' : ' is-closed'}${empty ? ' is-empty' : ''}`}>
              <ChevronDownIcon size={12} />
            </span>
            <FolderIcon size={14} className="wb-row-icon" />
            <span className="wb-fold-name">{folder.name}</span>
          </button>
          <Menu
            label={folder.name}
            panelWidth={168}
            trigger={
              <span className="wb-fold-more"><MoreIcon size={15} /></span>
            }
            items={[
              { label: t('dashboards.new'), onSelect: () => { void run(() => onNew(folder.id)) } },
              { label: t('dashboards.newFolder'), onSelect: () => setNaming({ parentId: folder.id }) },
              {
                label: t('dashboards.menuDelete'),
                tone: 'danger',
                onSelect: () => { setProblem(''); setDeleting(folder) },
              },
            ]}
          />
        </div>
        {open ? (
          <>
            {inside.map((one) => branch(one, depth + 1))}
            {here.map((one) => row(one, depth + 1))}
          </>
        ) : null}
      </Fragment>
    )
  }

  const roots = folders.filter((one) => !one.parentId || !folders.some((parent) => parent.id === one.parentId))
  const top = items.filter((one) => !one.folderId || !folders.some((folder) => folder.id === one.folderId))

  return (
    <div className="resource-directory">
      <DirectoryToolbar value={search} onChange={onSearch} placeholder={t('dashboards.searchPlaceholder')}
        controls={!index && total > 0
          ? <span className="resource-directory-count" aria-label={t('workbench.resultCount', { count: total })}>{total}</span> : null} />
      {createSlot ? createPortal(
        <Menu label={t('dashboards.create')} panelWidth={176}
          trigger={<Button variant={index ? 'primary' : 'secondary'} size="sm" loading={pending} iconLabel={t('dashboards.create')} icon={<PlusIcon size={16} />} />}
          items={[
            { label: t('dashboards.new'), onSelect: () => { void run(() => onNew(null), t('dashboards.new')) } },
            { label: t('dashboards.newFolder'), onSelect: () => { setProblem(''); setNaming({ parentId: null }) } },
          ]} />,
        createSlot
      ) : null}
      {pending ? <p className="field-hint" role="status">{t('dashboards.saving')}</p> : null}
      {problem && !naming && !deleting ? <p className="field-error" role="alert">{problem}</p> : null}
      {error ? <div className="content"><p className="field-error">{error instanceof Error ? error.message : String(error)}</p></div> : loading ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : !items.length && (!folders.length || filtered) ? (
        <EmptyState title={t(filtered ? 'common.nothingMatches' : 'dashboards.emptyTitle')} description={t(filtered ? 'dashboards.emptyFilteredHint' : 'dashboards.emptyHint')} />
      ) : (
        <div
          className={`access-list wb-tree${over === 'top' ? ' is-drop' : ''}`}
          role="list"
          aria-label={t('dashboards.title')}
          onDragOver={(event) => {
            event.preventDefault()
            setOver('top')
          }}
          onDrop={(event) => {
            event.preventDefault()
            dropOn(null)
          }}
        >
          {filtered ? items.map((one) => row(one, 0)) : <>
            {roots.map((one) => branch(one, 0))}
            {top.map((one) => row(one, 0))}
          </>}
          {hasMore ? <>
            <LoadMore fetching={fetching} onReach={onLoadMore} />
            <Button size="sm" disabled={fetching} onClick={onLoadMore}>{t('common.loadMore')}</Button>
          </> : null}
        </div>
      )}

      <Modal
        open={naming !== null}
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
      <Modal open={deleting !== null} onClose={() => { if (!pending) setDeleting(null) }}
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
