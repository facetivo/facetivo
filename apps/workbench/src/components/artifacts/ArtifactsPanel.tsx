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
  return (
    <aside className="wb-artifacts" style={expanded ? undefined : { width }}>
      <div className="wb-tabs" role="tablist" aria-label={t('workbench.artifacts')}>
        <div className="wb-tabs-strip">
          {tabs.map((tab) => (
            <div
              key={tab.id}
              className="wb-tab"
              data-active={tab.id === activeId || undefined}
              role="tab"
              aria-selected={tab.id === activeId}
              tabIndex={tab.id === activeId ? 0 : -1}
              onClick={() => onActivate(tab.id)}
              onKeyDown={(event) => {
                if (event.key === 'Enter' || event.key === ' ') {
                  event.preventDefault()
                  onActivate(tab.id)
                }
              }}
            >
              <span className="wb-tab-title">{tab.label ?? t('artifacts.newTab')}</span>
              <button
                type="button"
                className="wb-tab-close"
                aria-label={t('artifacts.closeTab')}
                onClick={(event) => {
                  event.stopPropagation()
                  onCloseTab(tab.id)
                }}
              >
                <CloseIcon size={12} />
              </button>
            </div>
          ))}
          <button
            type="button"
            className="wb-tabs-add"
            aria-label={t('artifacts.newTab')}
            title={t('artifacts.newTab')}
            onClick={onNewTab}
          >
            <PlusIcon size={14} />
          </button>
        </div>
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
      <div className="wb-artifacts-body">{children}</div>
    </aside>
  )
}
