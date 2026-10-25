import { useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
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
import { Button, Menu, Modal } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DocumentFormat, DocumentNode } from '@console/types'

interface Props {
  items: DocumentNode[]
  loading: boolean
  activeSlug: string | null
  /** The groups this reader is in: each one owns its own tree, and an empty one is still somewhere
   *  to put the first page. */
  groups: { id: string; name: string }[]
  /** Who is looking. Taking a page out of a group is its owner's decision, and the tree offers it
   *  to nobody else. */
  viewerId: string | null
  onSelect: (slug: string) => void
  onNew: (parentId: string | null, format: DocumentFormat, groupId: string | null) => void
  onMove: (slug: string, parentId: string | null, beforeId: string | null) => void
  /** A page changing home: into a group, or back to the person's own tree (nil). */
  onMoveHome: (slug: string, groupId: string | null) => Promise<void>
  onDelete: (node: DocumentNode) => Promise<void>
  onCollapse: () => void
}

type Zone = 'before' | 'inside' | 'after'

// Where a drop lands: the top and bottom edges of a row mean "beside it", the middle means
// "inside it". One gesture, three answers — the alternative is a separate reorder mode, and a tree
// that needs modes is a tree nobody reorders.
const EDGE = 0.3

// The column beside the page: the tree, in the order somebody put it in.
//
// Nesting is a rendering decision, not a server one — the list arrives flat and one walk turns it
// into a tree, because the server has no opinion about what to do with a page whose parent is gone
// and this does: it does not appear, which is the only honest thing a tree can do with an orphan.
export default function DocumentsPanel({
  items,
  loading,
  activeSlug,
  groups,
  viewerId,
  onSelect,
  onNew,
  onMove,
  onMoveHome,
  onDelete,
  onCollapse,
}: Props) {
  const { t } = useI18n()
  const [closed, setClosed] = useState<Set<string>>(new Set())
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

  const byID = useMemo(() => {
    const map = new Map<string, DocumentNode>()
    for (const node of items) map.set(node.id, node)
    return map
  }, [items])

  // Sibling sets are per tree: a page's parent only means something inside its own home, and two
  // homes both having a root is two lists, not one.
  const homeOf = (node: DocumentNode) => node.groupId ?? ''
  const siblingsOf = (home: string, parentId: string | null) => `${home}|${parentId ?? ''}`
  const children = useMemo(() => {
    const map = new Map<string, DocumentNode[]>()
    for (const node of items) {
      const key = `${node.groupId ?? ''}|${node.parentId ?? ''}`
      const siblings = map.get(key) ?? []
      siblings.push(node)
      map.set(key, siblings)
    }
    return map
  }, [items])

  const toggle = (id: string) =>
    setClosed((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  // A page may not land inside itself: the server refuses it, and the tree refuses to even show
  // that it would, because an outline that says "drop here" and then errors is worse than no line.
  const forbidden = (target: DocumentNode): boolean => {
    const source = dragged.current
    if (!source) return false
    for (let node: DocumentNode | undefined = target; node; ) {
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

  const commit = (target: DocumentNode, zone: Zone) => {
    const source = dragged.current
    if (!source || forbidden(target)) return
    if (zone === 'inside') {
      onMove(source.slug, target.id, null)
      return
    }
    const siblings = children.get(siblingsOf(homeOf(target), target.parentId)) ?? []
    if (zone === 'before') {
      onMove(source.slug, target.parentId, target.id)
      return
    }
    // After a row means in front of whatever follows it, or last in the group.
    const next = siblings[siblings.findIndex((one) => one.id === target.id) + 1]
    onMove(source.slug, target.parentId, next?.id ?? null)
  }

  // How many pages a delete would take with it. It is the tree's own answer, and the dialog has to
  // give it before somebody finds out afterwards.
  const countInside = (node: DocumentNode): number =>
    (children.get(siblingsOf(homeOf(node), node.id)) ?? []).reduce(
      (total, kid) => total + 1 + countInside(kid),
      0,
    )

  // A page's format is decided once, when it is made, so the new-page control has to ask before it
  // creates anything. Two items, because there are two answers.
  const newMenu = (parentId: string | null, groupId: string | null) => [
    {
      label: t('docs.newMarkdown'),
      icon: <PlusIcon size={13} />,
      onSelect: () => onNew(parentId, 'markdown', groupId),
    },
    {
      label: t('docs.newHtml'),
      icon: <PlusIcon size={13} />,
      onSelect: () => onNew(parentId, 'html', groupId),
    },
  ]

  // One item, whatever the deployment has in it: where a page goes is a question, and a question is
  // asked in a dialog, not spelled out as one line per possible answer in a menu.
  //
  // Not a drag either: a drag is a place among siblings, and this is a different home, which is a
  // different answer to "who reads it". Whoever drops a row by accident has dragged a page into a
  // folder; publishing a branch by accident is not a mistake a tree should make possible.
  const openMove = (node: DocumentNode) => {
    const from = node.groupId === null ? null : (groups.find((one) => one.id === node.groupId) ?? null)
    setTarget(node.groupId === null ? (groups[0] ?? null) : null)
    setMoving({ node, from, inside: countInside(node) })
  }

  const homeMenu = (node: DocumentNode) => {
    // Taking a page out of a group hides it from everybody else in it, so it is the owner's
    // decision — the server refuses it from a member, and the tree does not offer it. A page with
    // nowhere to go (no groups at all, and already personal) has nothing to offer either.
    if (node.groupId !== null && node.ownerId !== viewerId) return []
    if (node.groupId === null && groups.length === 0) return []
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

  const draw = (home: string, parentId: string | null, depth: number): React.ReactNode => {
    const nodes = children.get(siblingsOf(home, parentId)) ?? []
    return nodes.map((node) => {
      const kids = children.get(siblingsOf(home, node.id)) ?? []
      const shut = closed.has(node.id)
      const mark = drop?.id === node.id && !forbidden(node) ? drop.zone : null
      return (
        <div key={node.id}>
          <div
            className={`doc-row${node.slug === activeSlug ? ' doc-row-active' : ''}${
              dragging?.id === node.id ? ' doc-row-dragging' : ''
            }${mark ? ` doc-row-drop-${mark}` : ''}`}
            style={{ paddingLeft: 4 + depth * 12 }}
            draggable
            onDragStart={(event) => {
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
              if (!dragged.current || dragged.current.id === node.id) return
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
              commit(node, zone)
            }}
          >
            {kids.length > 0 ? (
              <button
                type="button"
                className="doc-twist"
                aria-label={shut ? t('docs.expand') : t('docs.collapse')}
                aria-expanded={!shut}
                onClick={() => toggle(node.id)}
              >
                {shut ? <ChevronRightIcon size={14} /> : <ChevronDownIcon size={14} />}
              </button>
            ) : (
              <span className="doc-twist" />
            )}
            <button
              type="button"
              className="doc-row-main"
              onClick={() => onSelect(node.slug)}
              onMouseEnter={(event) => {
                const label = event.currentTarget.querySelector('.doc-row-title')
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
              <span className="doc-row-title">{node.title || t('docs.untitled')}</span>
              {/* A page anybody here may open is worth marking in the tree it sits in: it is the
                  one property of a row that other people can act on. */}
              {node.visibility === 'public' ? (
                <span className="doc-row-public" title={t('docs.visibilityPublicHint')}>
                  <EyeIcon size={12} />
                </span>
              ) : null}
            </button>
            {/* One menu for the row, not two icons: a title column already gives up width to the
                twist and the mark, and a second control on hover re-cuts the text under the
                pointer. The menu is what the row does to the page it names. */}
            <Menu
              label={t('docs.rowMenu')}
              panelWidth={168}
              panelClassName="doc-menu"
              side="right"
              items={[
                ...newMenu(node.id, node.groupId ?? null),
                ...homeMenu(node),
                // Ending a page is its owner's decision, the same as taking it out of a group:
                // writing one is the group's, and that is not the same thing.
                ...(node.ownerId === viewerId
                  ? [
                      {
                        label: t('docs.delete'),
                        icon: <TrashIcon size={13} />,
                        tone: 'danger' as const,
                        onSelect: () => setDeleting({ node, inside: countInside(node) }),
                      },
                    ]
                  : []),
              ]}
            />
          </div>
          {!shut && kids.length > 0 ? draw(home, node.id, depth + 1) : null}
        </div>
      )
    })
  }

  return (
    <>
      <div className="wb-section-head">
        <button type="button" className="wb-section-title" aria-expanded onClick={onCollapse}>
          <span>{t('docs.title')}</span>
          <ChevronDownIcon size={12} />
        </button>
        <Menu
          label={t('docs.new')}
          panelWidth={180}
          trigger={<PlusIcon size={14} />}
          items={newMenu(null, null)}
        />
      </div>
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
      <div className="wb-panel-scroll">
        {loading ? <p className="wb-nav-empty">{t('docs.loading')}</p> : null}
        {!loading ? (
          <section className="doc-home">
            <div className="doc-home-head">
              <span className="doc-home-name">{t('docs.mine')}</span>
              <Menu
                label={t('docs.new')}
                panelWidth={180}
                trigger={<PlusIcon size={13} />}
                items={newMenu(null, null)}
              />
            </div>
            {draw('', null, 0)}
          </section>
        ) : null}
        {/* A group is a tree of its own, not a label on somebody's list: this is the whole reason
            pages belong to a group rather than to a person plus a share. */}
        {!loading
          ? groups.map((group) => (
              <section className="doc-home" key={group.id}>
                <div className="doc-home-head">
                  <span className="doc-home-name">{group.name}</span>
                  <Menu
                    label={t('docs.new')}
                    panelWidth={180}
                    trigger={<PlusIcon size={13} />}
                    items={newMenu(null, group.id)}
                  />
                </div>
                {draw(group.id, null, 0)}
              </section>
            ))
          : null}
      </div>
      <Modal
        open={moving !== null}
        onClose={() => setMoving(null)}
        size="sm"
        title={t('docs.moveTitle')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setMoving(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              loading={movingBusy}
              disabled={moving !== null && (target?.id ?? null) === (moving.node.groupId ?? null)}
              onClick={() => {
                const ask = moving
                if (!ask) return
                setMovingBusy(true)
                void onMoveHome(ask.node.slug, target?.id ?? null)
                  .then(() => setMoving(null))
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
            <p className="doc-delete-text">{moveText(moving)}</p>
          </>
        ) : null}
      </Modal>

      <Modal
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        size="sm"
        title={t('docs.deleteTitle')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setDeleting(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={removing}
              onClick={() => {
                const target = deleting
                if (!target) return
                setRemoving(true)
                void onDelete(target.node).finally(() => {
                  setRemoving(false)
                  setDeleting(null)
                })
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
      </Modal>
    </>
  )
}
