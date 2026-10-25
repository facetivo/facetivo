import { useMemo, useState } from 'react'
import { Button, Spinner } from '@console/components/ui'
import { ChevronDownIcon, PlusIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import type { Agent } from '@console/types'
import AgentGlyph from './AgentGlyph'

interface Props {
  /** Group names, so a row says which home the agent sits in rather than showing an id. */
  homes: { id: string; name: string }[]
  items: Agent[]
  loading: boolean
  activeId: string | null
  creating: boolean
  onSelect: (id: string) => void
  onNew: () => void
  onCollapse: () => void
}

/**
 * The agents column, beside the editor. It is the master half of a master-detail page rather than
 * a combobox that resets a form: an agent is a document somebody edits for a while, and losing the
 * list while editing it is what LibreChat's sidebar-swap builder does that this does not.
 */
export default function AgentsPanel({
  homes,
  items,
  loading,
  activeId,
  creating,
  onSelect,
  onNew,
  onCollapse,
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
      <div className="wb-section-head">
        <button
          type="button"
          className="wb-section-title"
          aria-expanded
          onClick={onCollapse}
        >
          <span>{t('agents.title')}</span>
          <ChevronDownIcon size={12} />
        </button>
        <button
          type="button"
          className="ag-panel-new"
          aria-label={t('agents.new')}
          title={t('agents.new')}
          onClick={onNew}
        >
          <PlusIcon size={15} />
        </button>
      </div>

      <div className="ag-search">
        <SearchIcon size={14} className="ag-search-icon" />
        <input
          className="ag-search-input"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder={t('agents.search')}
          aria-label={t('agents.searchLabel')}
        />
      </div>

      <div className="wb-panel-scroll ag-list">
        {loading ? (
          <div className="wb-blank">
            <Spinner />
          </div>
        ) : items.length === 0 ? (
          <div className="ag-list-empty">
            <p className="ag-list-empty-title">{t('agents.emptyTitle')}</p>
            <p className="ag-list-empty-text">{t('agents.emptyDescription')}</p>
            <Button variant="secondary" size="sm" icon={<PlusIcon size={13} />} onClick={onNew}>
              {t('agents.new')}
            </Button>
          </div>
        ) : shown.length === 0 ? (
          <p className="wb-nav-empty">{t('agents.emptyFiltered')}</p>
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
            const home = item.groupId ? homes.find((one) => one.id === item.groupId) : null
            const meta =
              home
                ? home.name
                : item.access === 'shared'
                ? t('agents.sharedBy', { name: item.ownerName ?? '' })
                : item.access === 'platform'
                  ? t('agents.platformAgent')
                  : description || item.modelId
            return (
              <button
                key={item.id}
                type="button"
                className={`ag-row${active ? ' ag-row-active' : ''}`}
                onClick={() => onSelect(item.id)}
                aria-current={active ? 'page' : undefined}
              >
                <span className="ag-row-icon">
                  <AgentGlyph icon={item.icon} size={16} />
                </span>
                <span className="ag-row-text">
                  <span className="ag-row-title">
                    <span className="ag-row-name">{name}</span>
                    {tag ? (
                      <span className={`ag-row-tag ag-row-tag-${item.access}`}>{tag}</span>
                    ) : null}
                  </span>
                  <span className="ag-row-meta">{meta}</span>
                </span>
              </button>
            )
          })
        )}
      </div>
    </>
  )
}
