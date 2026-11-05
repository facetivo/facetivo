import { Fragment, useState, type ReactNode } from 'react'
import { ChevronDownIcon, DashboardIcon, FolderIcon, PlusIcon } from '@console/components/icons'
import { Button, Field, Input, Menu, Modal, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DashboardFolder, DashboardSummary } from '@console/types'
import LoadMore from '../../components/LoadMore'
import { PanelBar } from '../shell/Pane'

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
  folders,
  loading,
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
  folders: DashboardFolder[]
  loading: boolean
  fetching: boolean
  hasMore: boolean
  onLoadMore: () => void
  activeId: string | null
  onSelect: (id: string) => void
  onNew: (folderId: string | null) => void
  onNewFolder: (name: string, parentId: string | null) => void
  onDeleteFolder: (id: string) => void
  onMove: (id: string, folderId: string | null) => void
}) {
  const { t } = useI18n()
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [naming, setNaming] = useState<{ parentId: string | null } | null>(null)
  const [name, setName] = useState('')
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
    if (dragging) onMove(dragging, folderId)
    setDragging(null)
    setOver(null)
  }

  const row = (one: DashboardSummary, depth: number) => (
    <div
      className={`access-row wb-leaf${one.id === activeId ? ' is-active' : ''}`}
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
          {one.name}
        </span>
      </button>
    </div>
  )

  const branch = (folder: DashboardFolder, depth: number): ReactNode => {
    const inside = folders.filter((one) => one.parentId === folder.id)
    const here = items.filter((one) => one.folderId === folder.id)
    const open = expanded.has(folder.id)
    const empty = inside.length === 0 && here.length === 0
    return (
      <Fragment key={folder.id}>
        <div
          className={`access-row wb-fold${over === folder.id ? ' is-drop' : ''}`}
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
              <button type="button" className="wb-fold-more" aria-label={folder.name}>
                ⋯
              </button>
            }
            items={[
              { label: t('dashboards.new'), onSelect: () => onNew(folder.id) },
              { label: t('dashboards.newFolder'), onSelect: () => setNaming({ parentId: folder.id }) },
              {
                label: t('dashboards.menuDelete'),
                tone: 'danger',
                onSelect: () => onDeleteFolder(folder.id),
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

  const roots = folders.filter((one) => !one.parentId)
  const top = items.filter((one) => !one.folderId)

  return (
    <>
      <PanelBar
        label={t('dashboards.title')}
        count={total}
        action={
          <Menu
            label={t('dashboards.new')}
            panelWidth={176}
            trigger={
              <Button
                size="sm"
                variant="ghost"
                icon={<PlusIcon size={14} />}
                aria-label={t('dashboards.new')}
                title={t('dashboards.new')}
              />
            }
            items={[
              { label: t('dashboards.new'), onSelect: () => onNew(null) },
              { label: t('dashboards.newFolder'), onSelect: () => setNaming({ parentId: null }) },
            ]}
          />
        }
      />
      {loading ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : (
        <div
          className={`access-list wb-tree${over === 'top' ? ' is-drop' : ''}`}
          onDragOver={(event) => {
            event.preventDefault()
            setOver('top')
          }}
          onDrop={(event) => {
            event.preventDefault()
            dropOn(null)
          }}
        >
          {roots.map((one) => branch(one, 0))}
          {top.map((one) => row(one, 0))}
          {hasMore ? <LoadMore fetching={fetching} onReach={onLoadMore} /> : null}
        </div>
      )}

      <Modal
        open={naming !== null}
        onClose={() => setNaming(null)}
        title={t('dashboards.newFolder')}
        footer={
          <>
            <Button variant="ghost" onClick={() => setNaming(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              disabled={name.trim() === ''}
              onClick={() => {
                if (naming) onNewFolder(name.trim(), naming.parentId)
                setName('')
                setNaming(null)
              }}
            >
              {t('common.save')}
            </Button>
          </>
        }
      >
        <Field label={t('dashboards.folderName')}>
          <Input value={name} autoFocus onChange={(event) => setName(event.target.value)} />
        </Field>
      </Modal>
    </>
  )
}
