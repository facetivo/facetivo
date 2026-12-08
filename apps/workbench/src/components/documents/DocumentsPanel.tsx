import { useMemo, useRef, useState, type CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { Link, useLocation } from 'react-router-dom'
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CodeIcon,
  EyeIcon,
  NotePenIcon,
  PlusIcon,
  TrashIcon,
  UsersIcon,
} from '@console/components/icons'
import { Button, Combobox, Field, Menu, Modal } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DocumentFormat, DocumentNode } from '@console/types'
import LoadMore from '../LoadMore'
import { DirectoryToolbar } from '../ResourceDirectory'

interface Props {
  readOnly?: boolean
  indexSearch?: string
  /** The top-level pages of this home that have arrived, each with everything filed under it. */
  items: DocumentNode[]
  loading: boolean
  error?: string
  onRetry?: () => void
  nextPageError?: string
  /** Another page of branches is on its way. */
  fetching: boolean
  hasMore: boolean
  onLoadMore: () => void
  activeId: string | null
  /** Every group the reader is in, including this one: a page moves between homes, and the dialog
   *  that asks has to name them all. */
  groups: { id: string; name: string }[]
  groupsLoading?: boolean
  groupsError?: string
  hasMoreGroups?: boolean
  onLoadMoreGroups?: () => void
  onRetryGroups?: () => void
  /** Who is looking. Taking a page out of a group is its owner's decision, and the tree offers it
   *  to nobody else. */
  viewerId: string | null
  creating?: boolean
  hrefFor: (id: string) => string
  onNew: (parentId: string | null, format: DocumentFormat) => void
  onMove: (id: string, parentId: string | null, beforeId: string | null) => void | Promise<void>
  /** A page changing home: into a group, or back to the person's own tree (nil). */
  onMoveHome: (id: string, groupId: string | null) => Promise<void>
  onDelete: (node: DocumentNode) => Promise<void>
}

type Zone = 'before' | 'inside' | 'after'

// The edges of a row place the page among siblings. The middle nests it under the row.
const EDGE = 0.3

export function documentCreateItems(
  t: ReturnType<typeof useI18n>['t'], creating: boolean, onCreate: (format: DocumentFormat) => void,
) {
  return [
    { label: t('docs.newMarkdown'), disabled: creating, onSelect: () => onCreate('markdown') },
    { label: t('docs.newHtml'), disabled: creating, onSelect: () => onCreate('html') },
  ].map((item) => ({ ...item, icon: <PlusIcon size={13} /> }))
}

// The column beside the page: the tree, in the order somebody put it in.
//
// Nesting is a rendering decision, not a server one — the list arrives flat and one walk turns it
// into a tree, because the server has no opinion about what to do with a page whose parent is gone
// and this does: it does not appear, which is the only honest thing a tree can do with an orphan.
export default function DocumentsPanel({
  readOnly = false,
  indexSearch,
  items,
  loading,
  error,
  onRetry,
  nextPageError,
  fetching,
  hasMore,
  onLoadMore,
  activeId,
  groups,
  groupsLoading = false,
  groupsError,
  hasMoreGroups = false,
  onLoadMoreGroups,
  onRetryGroups,
  viewerId,
  creating = false,
  hrefFor,
  onNew,
  onMove,
  onMoveHome,
  onDelete,
}: Props) {
  const { t, errorText } = useI18n()
  const location = useLocation()
  const [closed, setClosed] = useState<Set<string>>(new Set())
  const [search, setSearch] = useState('')
  const query = (indexSearch ?? search).trim().toLocaleLowerCase()
  const canMove = !readOnly && !query
  // The node being dragged is in a ref as well as in state: the state paints the row, but the drop
  // handler runs in the same burst as the start of the gesture and cannot wait for a render.
  const dragged = useRef<DocumentNode | null>(null)
  const [dragging, setDragging] = useState<DocumentNode | null>(null)
  // The full title of a row whose title the column had to cut. It is drawn here rather than left to
  // the browser's `title`, which arrives a second late and looks like the operating system rather
  // than like this application.
  const [peek, setPeek] = useState<{
    text: string
    top: number
    left: number
    side: 'above' | 'below'
  } | null>(null)
  const [drop, setDrop] = useState<{ id: string; zone: Zone } | null>(null)
  const [reorder, setReorder] = useState<{ node: DocumentNode; parentId: string; beforeId: string } | null>(null)
  const reordering = useRef(false)
  const [reorderBusy, setReorderBusy] = useState(false)
  const [reorderError, setReorderError] = useState('')
  // Deleting is the one thing here that cannot be undone, and the row it starts from is 30px tall:
  // so it asks in a dialog that can also say how much goes with it.
  const [deleting, setDeleting] = useState<{ node: DocumentNode; inside: number } | null>(null)
  const [removing, setRemoving] = useState(false)
  // A page changing home changes who can read it — the whole branch at once — so it asks, in a
  // dialog that also says how many pages travel. The destination is chosen there rather than in the
  // row's menu: a menu with one item per group in the deployment is a menu that grows with somebody
  // else's administration.
  const [moving, setMoving] = useState<{
    node: DocumentNode
    from: { id: string; name: string } | null
    inside: number
  } | null>(null)
  // Which home the page would land in: nil is the reader's own tree.
  const [target, setTarget] = useState<{ id: string; name: string } | null>(null)
  const [movingBusy, setMovingBusy] = useState(false)
  const [moveError, setMoveError] = useState('')
  const [deleteError, setDeleteError] = useState('')

  const byID = useMemo(() => {
    const map = new Map<string, DocumentNode>()
    for (const node of items) map.set(node.id, node)
    return map
  }, [items])

  // Sibling sets are per parent: a page's parent only means something among the pages that share
  // it, and the column is one home.
  const siblingsOf = (parentId: string | null) => parentId ?? ''
  const children = useMemo(() => {
    const map = new Map<string, DocumentNode[]>()
    for (const node of items) {
      const key = node.parentId ?? ''
      const siblings = map.get(key) ?? []
      siblings.push(node)
      map.set(key, siblings)
    }
    return map
  }, [items])

  const visible = useMemo(() => {
    if (!query) return null
    const matches = items.filter((node) => `${node.title}\n${node.slug}`.toLocaleLowerCase().includes(query))
    const included = new Set<string>()
    const includeChildren = (node: DocumentNode) => {
      if (included.has(node.id)) return
      included.add(node.id)
      for (const child of children.get(node.id) ?? []) includeChildren(child)
    }
    for (const match of matches) includeChildren(match)
    for (const match of matches) {
      let parent = match.parentId ? byID.get(match.parentId) : undefined
      while (parent && !included.has(parent.id)) {
        included.add(parent.id)
        parent = parent.parentId ? byID.get(parent.parentId) : undefined
      }
    }
    return included
  }, [byID, children, items, query])

  const toggle = (id: string) =>
    setClosed((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  // A page may not land inside itself: the server refuses it, and the tree refuses to even show
  // that it would, because an outline that says "drop here" and then errors is worse than no line.
  const insideBranch = (source: DocumentNode, target: DocumentNode) => {
    for (let node: DocumentNode | undefined = target; node;) {
      if (node.id === source.id) return true
      node = node.parentId ? byID.get(node.parentId) : undefined
    }
    return false
  }

  const zoneOf = (event: React.DragEvent<HTMLDivElement>): Zone => {
    const rect = event.currentTarget.getBoundingClientRect()
    const at = (event.clientY - rect.top) / rect.height
    if (at < EDGE) return 'before'
    if (at > 1 - EDGE) return 'after'
    return 'inside'
  }

  const commitDrop = async (target: DocumentNode, zone: Zone) => {
    const source = dragged.current
    if (!canMove || !source || insideBranch(source, target)) return
    const siblings = children.get(siblingsOf(target.parentId)) ?? []
    const next = siblings[siblings.findIndex((one) => one.id === target.id) + 1]
    if (zone === 'after' && next?.id === source.id) return
    try {
      await onMove(source.id, zone === 'inside' ? target.id : target.parentId,
        zone === 'inside' ? null : zone === 'before' ? target.id : next?.id ?? null)
    } catch (failure) {
      setReorderError(errorText(failure))
    }
  }

  const openReorder = (node: DocumentNode) => {
    const siblings = children.get(siblingsOf(node.parentId)) ?? []
    const after = siblings[siblings.findIndex((item) => item.id === node.id) + 1]
    setReorderError('')
    setReorder({ node, parentId: node.parentId ?? '', beforeId: after?.id ?? '' })
  }

  const moveInOutline = async () => {
    if (!reorder || reordering.current) return
    reordering.current = true
    setReorderBusy(true)
    setReorderError('')
    try {
      await onMove(reorder.node.id, reorder.parentId || null, reorder.beforeId || null)
      setClosed((previous) => {
        const next = new Set(previous)
        next.delete(reorder.parentId)
        return next
      })
      setReorder(null)
    } catch (failure) {
      setReorderError(errorText(failure))
    } finally {
      reordering.current = false
      setReorderBusy(false)
    }
  }

  // How many pages a delete would take with it. It is the tree's own answer, and the dialog has to
  // give it before somebody finds out afterwards.
  const countInside = (node: DocumentNode): number =>
    (children.get(siblingsOf(node.id)) ?? []).reduce(
      (total, kid) => total + 1 + countInside(kid),
      0,
    )

  // One item, whatever the deployment has in it: where a page goes is a question, and a question is
  // asked in a dialog, not spelled out as one line per possible answer in a menu.
  //
  // Not a drag either: a drag is a place among siblings, and this is a different home, which is a
  // different answer to "who reads it". Whoever drops a row by accident has dragged a page into a
  // folder; publishing a branch by accident is not a mistake a tree should make possible.
  const openMove = (node: DocumentNode) => {
    const from = node.groupId === null ? null : (groups.find((one) => one.id === node.groupId) ?? { id: node.groupId, name: node.groupId })
    setTarget(node.groupId === null ? (groups[0] ?? null) : null)
    setMoveError('')
    setMoving({ node, from, inside: countInside(node) })
  }

  const homeMenu = (node: DocumentNode) => {
    // Taking a page out of a group hides it from everybody else in it, so it is the owner's
    // decision — the server refuses it from a member, and the tree does not offer it. A page with
    // nowhere to go (no groups at all, and already personal) has nothing to offer either.
    if (node.groupId !== null && node.ownerId !== viewerId) return []
    if (node.groupId === null && groups.length === 0 && !groupsLoading && !groupsError) return []
    return [
      {
        label: t('docs.move'),
        icon: <UsersIcon size={13} />,
        onSelect: () => openMove(node),
      },
    ]
  }

  // What the chosen home means for who can read the page — said before the choice is made, not
  // after. It is the whole reason moving a page is not a drag.
  const moveText = (ask: NonNullable<typeof moving>): string => {
    const title = ask.node.title || t('docs.untitled')
    if (target !== null) {
      return t(ask.inside > 0 ? 'docs.moveIntoGroup' : 'docs.moveIntoGroupLeaf', {
        title,
        n: ask.inside,
        group: target.name,
      })
    }
    return t(ask.inside > 0 ? 'docs.moveOutOfGroup' : 'docs.moveOutOfGroupLeaf', {
      title,
      n: ask.inside,
      group: ask.from?.name ?? t('docs.mine'),
    })
  }

  const draw = (parentId: string | null, depth: number): React.ReactNode => {
    const nodes = (children.get(siblingsOf(parentId)) ?? []).filter((node) => !visible || visible.has(node.id))
    return nodes.map((node) => {
      const kids = (children.get(siblingsOf(node.id)) ?? []).filter((child) => !visible || visible.has(child.id))
      const shut = !query && closed.has(node.id)
      const mark = canMove && drop?.id === node.id && dragged.current && !insideBranch(dragged.current, node) ? drop.zone : null
      return (
        <div key={node.id}>
          <div
            className={`wb-row wb-directory-entry${node.id === activeId ? ' wb-row-on' : ''}${
              canMove && dragging?.id === node.id ? ' wb-row-dragging' : ''
            }${mark ? ` wb-row-drop-${mark}` : ''}`}
            style={{ '--directory-entry-indent': `min(${depth * 14}px, 4rem)` } as CSSProperties}
            role="group"
            aria-label={node.title || t('docs.untitled')}
            draggable={canMove}
            onDragStart={(event) => {
              if (!canMove) return
              event.dataTransfer.effectAllowed = 'move'
              event.dataTransfer.setData('text/plain', node.id)
              dragged.current = node
              setDragging(node)
            }}
            onDragEnd={() => {
              dragged.current = null
              setDragging(null)
              setDrop(null)
            }}
            onDragOver={(event) => {
              if (!canMove || !dragged.current || insideBranch(dragged.current, node)) return
              event.preventDefault()
              event.dataTransfer.dropEffect = 'move'
              const zone = zoneOf(event)
              if (drop?.id !== node.id || drop.zone !== zone) setDrop({ id: node.id, zone })
            }}
            onDragLeave={() => {
              if (drop?.id === node.id) setDrop(null)
            }}
            onDrop={(event) => {
              event.preventDefault()
              const zone = zoneOf(event)
              setDrop(null)
              setReorderError('')
              void commitDrop(node, zone)
            }}
          >
            {kids.length > 0 ? (
              <button
                type="button"
                className="wb-row-twist"
                aria-label={shut ? t('docs.expand') : t('docs.collapse')}
                aria-expanded={!shut}
                onClick={() => toggle(node.id)}
              >
                {shut ? <ChevronRightIcon size={14} /> : <ChevronDownIcon size={14} />}
              </button>
            ) : (
              <span className="wb-row-twist" />
            )}
            <Link
              className="wb-row-main"
              aria-current={node.id === activeId ? 'page' : undefined}
              to={node.id === activeId ? location.pathname + location.search + location.hash : hrefFor(node.id)}
              replace={node.id === activeId}
              state={node.id === activeId ? { ...location.state, workPaneList: undefined } : undefined}
              onMouseEnter={(event) => {
                const label = event.currentTarget.querySelector('.wb-row-name')
                // Only what was cut: a tooltip over a title nobody had to shorten is noise that
                // teaches people to ignore tooltips.
                if (!label || label.scrollWidth <= label.clientWidth + 1) return
                const rect = event.currentTarget.getBoundingClientRect()
                // Above the row, unless there is no room above it: the first row of a scrolled-to
                // top column has the panel's own header over it, and a bubble clipped by the
                // window edge says nothing.
                const side = rect.top < 56 ? 'below' : 'above'
                setPeek({
                  text: node.title || t('docs.untitled'),
                  top: side === 'below' ? rect.bottom + 6 : rect.top - 6,
                  left: Math.max(8, Math.min(rect.left, window.innerWidth - 340)),
                  side,
                })
              }}
              onMouseLeave={() => setPeek(null)}
            >
              {node.format === 'html' ? <CodeIcon size={15} /> : <NotePenIcon size={15} />}
              <span className="wb-row-text">
                <span className="wb-row-title">
                  <span className="wb-row-name">{node.title || t('docs.untitled')}</span>
                  {/* A page anybody here may open is worth marking in the tree it sits in: it is
                      the one property of a row that other people can act on. */}
                  {!node.groupId && node.visibility === 'public' ? (
                    <span className="wb-row-flag" title={t('docs.audienceDeployment')}>
                      <EyeIcon size={12} />
                    </span>
                  ) : null}
                </span>
              </span>
            </Link>
            {/* One menu for the row, not two icons: a title column already gives up width to the
                twist and the mark, and a second control on hover re-cuts the text under the
                pointer. The menu is what the row does to the page it names. */}
            {!readOnly ? <Menu
              label={t('docs.rowMenu')}
              panelWidth={168}
              panelClassName="doc-menu"
              side="right"
              items={[
                ...documentCreateItems(t, creating, (format) => onNew(node.id, format)),
                { label: t('docs.moveInOutline'), onSelect: () => openReorder(node) },
                ...homeMenu(node),
                // Ending a page is its owner's decision, the same as taking it out of a group:
                // writing one is the group's, and that is not the same thing.
                ...(node.ownerId === viewerId
                  ? [
                      {
                        label: t('docs.delete'),
                        icon: <TrashIcon size={13} />,
                        tone: 'danger' as const,
                        onSelect: () => { setDeleteError(''); setDeleting({ node, inside: countInside(node) }) },
                      },
                    ]
                  : []),
              ]}
            /> : null}
          </div>
          {!shut && kids.length > 0 ? draw(node.id, depth + 1) : null}
        </div>
      )
    })
  }

  return (
    <div className={`wb-doc-workspace wb-document-list${indexSearch === undefined ? ' resource-directory' : ''}`}>
      {indexSearch === undefined ? <DirectoryToolbar value={search} onChange={setSearch} placeholder={t('docs.searchLoaded')} /> : null}
      {peek
        ? createPortal(
            <div
              className="doc-peek"
              data-side={peek.side}
              style={{ top: peek.top, left: peek.left }}
              role="tooltip"
            >
              {peek.text}
            </div>,
            document.body,
          )
        : null}
      <div className="wb-pane-scroll wb-directory-scroll">
        {loading ? <p className="wb-pane-empty" role="status">{t('docs.loading')}</p> : null}
        {error ? <div role="alert" className="wb-pane-empty">{error}{' '}
          {onRetry ? <Button size="sm" onClick={onRetry}>{t('common.retry')}</Button> : null}
        </div> : null}
        {!loading && !error && items.length === 0 ? (
          <p className="wb-pane-empty">{t('docs.empty')}</p>
        ) : null}
        {!loading && !error && items.length > 0 && visible?.size === 0 ? <p className="wb-pane-empty">{t('common.nothingMatches')}</p> : null}
        {!loading ? (
          <div className="doc-tree">
            {draw(null, 0)}
            {nextPageError ? <div role="alert" className="wb-pane-empty">{nextPageError}{' '}
              <Button size="sm" loading={fetching} onClick={onLoadMore}>{t('common.retry')}</Button>
            </div> : hasMore ? <LoadMore fetching={fetching} onReach={onLoadMore} /> : null}
          </div>
        ) : null}
      </div>
      {!reorder && reorderError ? <p role="alert" className="wb-pane-empty">{reorderError}</p> : null}
      {reorder && !readOnly ? <Modal open size="sm" title={t('docs.moveInOutline')}
        onClose={() => { if (!reordering.current) { setReorder(null); setReorderError('') } }}
        footer={<>
          <Button variant="ghost" disabled={reorderBusy} onClick={() => { setReorder(null); setReorderError('') }}>{t('common.cancel')}</Button>
          <Button loading={reorderBusy} onClick={() => void moveInOutline()}>{t('docs.moveConfirm')}</Button>
        </>}>
        <div className="dialog-stack">
          <p className="doc-move-legend">{reorder.node.title || t('docs.untitled')}</p>
          <Field label={t('docs.outlineParent')}>
            <Combobox value={reorder.parentId} disabled={reorderBusy}
              onChange={(parentId) => setReorder({ ...reorder, parentId, beforeId: '' })}
              options={[{ value: '', label: t('docs.outlineRoot') }, ...items.filter((node) => !insideBranch(reorder.node, node)).map((node) => {
                const path = [node.title || t('docs.untitled')]
                for (let parent = node.parentId; parent;) {
                  const page = byID.get(parent)
                  if (!page) break
                  path.unshift(page.title || t('docs.untitled'))
                  parent = page.parentId
                }
                return { value: node.id, label: path.join(' / ') }
              })]} />
          </Field>
          <Field label={t('docs.outlinePosition')}>
            <Combobox value={reorder.beforeId} disabled={reorderBusy}
              onChange={(beforeId) => setReorder({ ...reorder, beforeId })}
              options={[...(children.get(reorder.parentId) ?? []).filter((node) => node.id !== reorder.node.id)
                .map((node) => ({ value: node.id, label: t('docs.outlineBefore', { title: node.title || t('docs.untitled') }) })),
                { value: '', label: t('docs.outlineEnd') }]} />
          </Field>
          {reorderError ? <p role="alert" className="field-error">{reorderError}</p> : null}
        </div>
      </Modal> : null}
      <Modal
        open={!readOnly && moving !== null}
        onClose={() => { if (!movingBusy) setMoving(null) }}
        size="sm"
        title={t('docs.moveTitle')}
        footer={
          <>
            <Button variant="secondary" disabled={movingBusy} onClick={() => setMoving(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              loading={movingBusy}
              disabled={moving !== null && (target?.id ?? null) === (moving.node.groupId ?? null)}
              onClick={() => {
                const ask = moving
                if (!ask || movingBusy) return
                setMoveError('')
                setMovingBusy(true)
                void onMoveHome(ask.node.id, target?.id ?? null)
                  .then(() => setMoving(null))
                  .catch((failure) => setMoveError(errorText(failure)))
                  .finally(() => setMovingBusy(false))
              }}
            >
              {t('docs.moveConfirm')}
            </Button>
          </>
        }
      >
        {moving ? (
          <>
            <p className="doc-move-legend">{t('docs.moveWhere')}</p>
            <div className="doc-move-homes" role="radiogroup" aria-label={t('docs.moveTitle')}>
              {([{ id: null, name: t('docs.mine') }, ...groups] as {
                id: string | null
                name: string
              }[]).map((home) => {
                const chosen = (home.id ?? null) === (target?.id ?? null)
                const here = (home.id ?? null) === (moving.node.groupId ?? null)
                return (
                  <button
                    key={home.id ?? 'mine'}
                    type="button"
                    role="radio"
                    disabled={movingBusy}
                    aria-checked={chosen}
                    className="doc-move-home"
                    data-chosen={chosen || undefined}
                    data-here={here || undefined}
                    onClick={() => setTarget(home.id === null ? null : { id: home.id, name: home.name })}
                  >
                    {home.id === null ? <NotePenIcon size={14} /> : <UsersIcon size={14} />}
                    <span className="doc-move-home-name">{home.name}</span>
                    {here ? <span className="doc-move-here">{t('docs.moveHere')}</span> : null}
                    {chosen ? <CheckIcon size={14} /> : null}
                  </button>
                )
              })}
            </div>
            {groupsLoading ? <p role="status">{t('docs.loading')}</p> : null}
            {groupsError ? <p role="alert">{groupsError} <Button onClick={onRetryGroups}>{t('docs.reload')}</Button></p> : null}
            {hasMoreGroups ? <Button disabled={groupsLoading || movingBusy} onClick={onLoadMoreGroups}>{t('common.loadMore')}</Button> : null}
            <p className="doc-delete-text">{moveText(moving)}</p>
            {moveError ? <p role="alert">{moveError}</p> : null}
          </>
        ) : null}
      </Modal>

      <Modal
        open={!readOnly && deleting !== null}
        onClose={() => { if (!removing) setDeleting(null) }}
        size="sm"
        title={t('docs.deleteTitle')}
        footer={
          <>
            <Button variant="secondary" disabled={removing} onClick={() => setDeleting(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={removing}
              onClick={() => {
                const target = deleting
                if (!target || removing) return
                setDeleteError('')
                setRemoving(true)
                void onDelete(target.node)
                  .then(() => setDeleting(null))
                  .catch((failure) => setDeleteError(errorText(failure)))
                  .finally(() => setRemoving(false))
              }}
            >
              {t('docs.deleteConfirm')}
            </Button>
          </>
        }
      >
        {deleting ? (
          <p className="doc-delete-text">
            {t(deleting.inside > 0 ? 'docs.deleteTree' : 'docs.deleteLeaf', {
              title: deleting.node.title || t('docs.untitled'),
              n: deleting.inside,
            })}
          </p>
        ) : null}
        {deleteError ? <p role="alert">{deleteError}</p> : null}
      </Modal>
    </div>
  )
}
