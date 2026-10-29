import { useMemo, useState } from 'react'
import { Spinner } from '@console/components/ui'
import { PlusIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import type { Agent } from '@console/types'
import { PanelBar, PanelSearch } from '../../pages/shell/Pane'
import AgentGlyph from './AgentGlyph'

interface Props {
  items: Agent[]
  loading: boolean
  activeId: string | null
  creating: boolean
  onSelect: (id: string) => void
  onNew: () => void
}

/**
 * The agents column, beside the editor. It is the master half of a master-detail page rather than
 * a combobox that resets a form: an agent is a document somebody edits for a while, and losing the
 * list while editing it is what LibreChat's sidebar-swap builder does that this does not.
 */
export default function AgentsPanel({
  items,
  loading,
  activeId,
  creating,
  onSelect,
  onNew,
}: Props) {
  const { t, locale } = useI18n()
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()

  const shown = useMemo(() => {
    if (!query) return items
    return items.filter((item) =>
      [
        ...Object.values(item.name),
        ...Object.values(item.description),
        item.modelId,
        item.ownerName ?? '',
      ]
        .join(' ')
        .toLowerCase()
        .includes(query),
    )
  }, [items, query])

  return (
    <>
      <PanelBar
        label={t('agents.title')}
        count={items.length}
        action={
          <button
            type="button"
            className="wb-pane-btn"
            aria-label={t('agents.new')}
            title={t('agents.new')}
            onClick={onNew}
          >
            <PlusIcon size={15} />
          </button>
        }
      />

      <PanelSearch
        value={search}
        onChange={setSearch}
        placeholder={t('agents.search')}
        icon={<SearchIcon size={14} />}
      />

      <div className="wb-pane-scroll">
        {loading ? (
          <div className="wb-blank">
            <Spinner />
          </div>
        ) : items.length === 0 ? (
          <p className="wb-pane-empty">{t('agents.emptyTitle')}</p>
        ) : shown.length === 0 ? (
          <p className="wb-pane-empty">{t('agents.emptyFiltered')}</p>
        ) : (
          shown.map((item) => {
            const active = creating ? false : item.id === activeId
            const tag =
              item.access === 'shared'
                ? t('agents.sharedTag')
                : item.access === 'platform'
                  ? t('agents.platformTag')
                  : ''
            const name = localizedText(item.name, item.defaultLocale, locale)
            const description = localizedText(
              item.description,
              item.defaultLocale,
              locale,
            )
            // The home is not repeated on every row: the whole column is one space.
            const meta =
              item.access === 'shared'
                ? t('agents.sharedBy', { name: item.ownerName ?? '' })
                : item.access === 'platform'
                  ? t('agents.platformAgent')
                  : description || item.modelId
            return (
              <button
                key={item.id}
                type="button"
                className={`wb-row${active ? ' wb-row-on' : ''}`}
                onClick={() => onSelect(item.id)}
                aria-current={active ? 'page' : undefined}
              >
                <span className="wb-row-icon">
                  <AgentGlyph icon={item.icon} size={16} />
                </span>
                <span className="wb-row-text">
                  <span className="wb-row-title">
                    <span className="wb-row-name">{name}</span>
                    {tag ? (
                      <span className={`wb-row-tag wb-row-tag-${item.access}`}>{tag}</span>
                    ) : null}
                  </span>
                  <span className="wb-row-meta">{meta}</span>
                </span>
              </button>
            )
          })
        )}
      </div>
    </>
  )
}
