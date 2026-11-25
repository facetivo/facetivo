import { Button, Spinner } from '@console/components/ui'
import { PlusIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import type { Agent } from '@console/types'
import LoadMore from '../LoadMore'
import { PanelBar, PanelSearch } from '../../pages/shell/Pane'
import AgentGlyph from './AgentGlyph'

interface Props {
  items: Agent[]
  /** How many this space has, arrived or not. */
  total: number
  loading: boolean
  error?: string
  onRetry?: () => void
  fetching: boolean
  hasMore: boolean
  onLoadMore: () => void
  /** What is in the search box, and where it is kept: the box searches the space rather than the
   *  rows that have arrived, so the term belongs to the query and not to this column. */
  search: string
  onSearch: (value: string) => void
  /** Whether a term is in force, so an empty answer can say "nothing matched". */
  searching: boolean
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
  total,
  loading,
  error,
  onRetry,
  fetching,
  hasMore,
  onLoadMore,
  search,
  onSearch,
  searching,
  activeId,
  creating,
  onSelect,
  onNew,
}: Props) {
  const { t, locale } = useI18n()

  return (
    <>
      <PanelBar
        label={t('agents.title')}
        count={total}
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
        onChange={onSearch}
        placeholder={t('agents.search')}
        icon={<SearchIcon size={14} />}
      />

      <div className="wb-pane-scroll">
        {error ? <p role="alert" className="wb-pane-empty">{error} <Button onClick={onRetry}>{t('docs.reload')}</Button></p> : null}
        {loading ? (
          <div className="wb-blank">
            <Spinner />
          </div>
        ) : items.length === 0 && !error ? (
          <p className="wb-pane-empty">
            {searching ? t('agents.emptyFiltered') : t('agents.emptyTitle')}
          </p>
        ) : (
          <>
            {items.map((item) => {
              const active = creating ? false : item.id === activeId
              const tag =
                item.access === 'shared'
                  ? t('agents.sharedTag')
                  : item.access === 'platform'
                    ? t('agents.platformTag')
                    : ''
              const name = localizedText(item.name, item.defaultLocale, locale)
              const description = localizedText(item.description, item.defaultLocale, locale)
              const meta =
                item.access === 'shared'
                  ? t('agents.sharedBy', { name: item.ownerName || item.ownerId })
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
            })}
            {hasMore ? <LoadMore fetching={fetching} onReach={onLoadMore} /> : null}
          </>
        )}
      </div>
    </>
  )
}
