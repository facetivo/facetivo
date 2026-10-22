import { useMemo, useRef, useState } from 'react'
import {
  ChevronDownIcon,
  ChevronRightIcon,
  CodeIcon,
  NotePenIcon,
  PlusIcon,
} from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { DocumentNode } from '@console/types'

interface Props {
  items: DocumentNode[]
  loading: boolean
  activeSlug: string | null
  onSelect: (slug: string) => void
  onNew: (parentId: string | null) => void
  onMove: (slug: string, parentId: string | null, beforeId: string | null) => void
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
  onSelect,
  onNew,
  onMove,
  onCollapse,
}: Props) {
  const { t } = useI18n()
  const [closed, setClosed] = useState<Set<string>>(new Set())
  // The node being dragged is in a ref as well as in state: the state paints the row, but the drop
  // handler runs in the same burst as the start of the gesture and cannot wait for a render.
  const dragged = useRef<DocumentNode | null>(null)
  const [dragging, setDragging] = useState<DocumentNode | null>(null)
  const [drop, setDrop] = useState<{ id: string; zone: Zone } | null>(null)

  const byID = useMemo(() => {
    const map = new Map<string, DocumentNode>()
    for (const node of items) map.set(node.id, node)
    return map
  }, [items])

  const children = useMemo(() => {
    const map = new Map<string | null, DocumentNode[]>()
    for (const node of items) {
      const siblings = map.get(node.parentId) ?? []
      siblings.push(node)
      map.set(node.parentId, siblings)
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
    const siblings = children.get(target.parentId) ?? []
    if (zone === 'before') {
      onMove(source.slug, target.parentId, target.id)
      return
    }
    // After a row means in front of whatever follows it, or last in the group.
    const next = siblings[siblings.findIndex((one) => one.id === target.id) + 1]
    onMove(source.slug, target.parentId, next?.id ?? null)
  }

  const draw = (parentId: string | null, depth: number): React.ReactNode => {
    const nodes = children.get(parentId) ?? []
    return nodes.map((node) => {
      const kids = children.get(node.id) ?? []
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
            <button type="button" className="doc-row-main" onClick={() => onSelect(node.slug)}>
              {node.format === 'html' ? <CodeIcon size={15} /> : <NotePenIcon size={15} />}
              <span className="doc-row-title">{node.title || t('docs.untitled')}</span>
            </button>
            <button
              type="button"
              className="doc-row-add"
              aria-label={t('docs.newChild')}
              title={t('docs.newChild')}
              onClick={() => onNew(node.id)}
            >
              <PlusIcon size={12} />
            </button>
          </div>
          {!shut && kids.length > 0 ? draw(node.id, depth + 1) : null}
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
        <button
          type="button"
          className="ag-panel-new"
          aria-label={t('docs.new')}
          title={t('docs.new')}
          onClick={() => onNew(null)}
        >
          <PlusIcon size={14} />
        </button>
      </div>
      <div className="wb-panel-scroll">
        {loading ? <p className="wb-nav-empty">{t('docs.loading')}</p> : null}
        {!loading && items.length === 0 ? <p className="wb-nav-empty">{t('docs.empty')}</p> : null}
        {draw(null, 0)}
      </div>
    </>
  )
}
