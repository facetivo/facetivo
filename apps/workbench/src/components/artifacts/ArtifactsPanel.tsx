import { useId, useRef } from 'react'
import type { ReactNode } from 'react'
import {
  ArrowUpRightIcon,
  CloseIcon,
  MaximizeIcon,
  MinimizeIcon,
  PanelRightIcon,
  PlusIcon,
} from '@console/components/icons'
import { IconButton } from '@console/components/ui'
import { useI18n } from '@console/i18n'

export interface ArtifactTab {
  id: string
  /** What the strip calls it. Null is a tab that has not been given anything yet: a picker body. */
  label: string | null
}

// The column beside a conversation, with tabs: what is being worked on sits next to what is being
// said, and more than one thing can be. It is a frame — the tab strip, the three controls that are
// always true of it (bigger, closed, out to a window) and a body — so a page joins by being a child
// rather than by knowing where it is shown.
//
// The strip is not a file tree. It is the small set of things this conversation has open, ordered by
// when they were opened, because that is what a person is holding in their head while they talk.
export default function ArtifactsPanel({
  width,
  expanded,
  tabs,
  activeId,
  children,
  onActivate,
  onCloseTab,
  onNewTab,
  onToggleExpanded,
  onClose,
  onOpenFull,
}: {
  width: number
  expanded: boolean
  tabs: ArtifactTab[]
  activeId: string | null
  children: ReactNode
  onActivate: (id: string) => void
  onCloseTab: (id: string) => void
  onNewTab: () => void
  onToggleExpanded: () => void
  onClose: () => void
  /** Absent when what is inside already fills the window, or has no page of its own. */
  onOpenFull?: () => void
}) {
  const { t } = useI18n()
  const panelId = useId()
  const tabButtons = useRef(new Map<string, HTMLButtonElement>())
  const addTabButton = useRef<HTMLButtonElement>(null)
  const activeTab = tabs.find((tab) => tab.id === activeId)
  const focusTab = (id: string) => {
    onActivate(id)
    tabButtons.current.get(id)?.focus()
  }
  const closeTab = (id: string) => {
    const index = tabs.findIndex((tab) => tab.id === id)
    const next = activeId !== id && activeTab ? activeTab : tabs[index + 1] ?? tabs[index - 1]
    onCloseTab(id)
    requestAnimationFrame(() => (next ? tabButtons.current.get(next.id) : addTabButton.current)?.focus())
  }
  return (
    <aside className="wb-artifacts" aria-label={t('workbench.artifacts')} data-expanded={expanded || undefined} style={expanded ? undefined : { width }}>
      <div className="wb-tabs">
        <div className="wb-tabs-strip" role="tablist" aria-label={t('workbench.artifacts')}>
          {tabs.map((tab) => (
            <div
              key={tab.id}
              className="wb-tab"
              data-active={tab.id === activeId || undefined}
              role="presentation"
            >
              <button
                ref={(node) => {
                  if (node) tabButtons.current.set(tab.id, node)
                  else tabButtons.current.delete(tab.id)
                }}
                id={`${panelId}-tab-${tab.id}`}
                type="button"
                className="wb-tab-select"
                role="tab"
                aria-selected={tab.id === activeId}
                aria-controls={panelId}
                tabIndex={tab.id === (activeTab?.id ?? tabs[0]?.id) ? 0 : -1}
                title={tab.label ?? t('artifacts.newTab')}
                onClick={() => onActivate(tab.id)}
                onKeyDown={(event) => {
                  const index = tabs.findIndex((item) => item.id === tab.id)
                  let next: number | undefined
                  if (event.key === 'ArrowRight') next = (index + 1) % tabs.length
                  if (event.key === 'ArrowLeft') next = (index - 1 + tabs.length) % tabs.length
                  if (event.key === 'Home') next = 0
                  if (event.key === 'End') next = tabs.length - 1
                  if (next !== undefined) {
                    event.preventDefault()
                    focusTab(tabs[next].id)
                  } else if (event.key === 'Delete') {
                    event.preventDefault()
                    closeTab(tab.id)
                  }
                }}
              >
                <span className="wb-tab-title">{tab.label ?? t('artifacts.newTab')}</span>
              </button>
              <button
                type="button"
                className="wb-tab-close"
                aria-label={`${t('artifacts.closeTab')}: ${tab.label ?? t('artifacts.newTab')}`}
                title={t('artifacts.closeTab')}
                tabIndex={tab.id === (activeTab?.id ?? tabs[0]?.id) ? 0 : -1}
                onClick={() => closeTab(tab.id)}
              >
                <CloseIcon size={12} />
              </button>
            </div>
          ))}
        </div>
        <button
          ref={addTabButton}
          type="button"
          className="wb-tabs-add"
          aria-label={t('artifacts.newTab')}
          title={t('artifacts.newTab')}
          onClick={onNewTab}
        >
          <PlusIcon size={14} />
        </button>
        <div className="wb-tabs-actions">
          {onOpenFull ? (
            <IconButton label={t('workbench.openAsPage')} onClick={onOpenFull}>
              <ArrowUpRightIcon size={15} />
            </IconButton>
          ) : null}
          <IconButton
            label={expanded ? t('workbench.restoreArtifacts') : t('workbench.maximizeArtifacts')}
            aria-pressed={expanded}
            onClick={onToggleExpanded}
          >
            {expanded ? <MinimizeIcon size={15} /> : <MaximizeIcon size={15} />}
          </IconButton>
          <IconButton label={t('workbench.collapseArtifacts')} onClick={onClose}>
            <PanelRightIcon size={15} />
          </IconButton>
        </div>
      </div>
      <div id={panelId} className="wb-artifacts-body" role="tabpanel" aria-labelledby={activeTab ? `${panelId}-tab-${activeTab.id}` : undefined} aria-label={activeTab ? undefined : t('workbench.artifacts')} tabIndex={0}>{children}</div>
    </aside>
  )
}
