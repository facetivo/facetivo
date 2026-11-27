import { Spinner } from '@console/components/ui'
import { KeyIcon, PlusIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { Preset } from '@console/types'
import LoadMore from '../LoadMore'
import { PanelBar, PanelSearch } from '../../pages/shell/Pane'

interface Props {
  items: Preset[]
  /** How many this space has, arrived or not. */
  total: number
  loading: boolean
  fetching: boolean
  hasMore: boolean
  onLoadMore: () => void
  /** What is in the search box, which searches the space rather than the rows that have arrived. */
  search: string
  onSearch: (value: string) => void
  /** Whether a term is in force, so an empty answer can say "nothing matched". */
  searching: boolean
  activeKey: string | null
  onSelect: (preset: Preset) => void
  onNew: () => void
}

/**
 * The presets column, beside the editor — the same master-detail shape the agents page has, because
 * a preset is a piece of writing somebody edits for a while rather than a dialog.
 */
export default function PresetsPanel({
  items,
  total,
  loading,
  fetching,
  hasMore,
  onLoadMore,
  search,
  onSearch,
  searching,
  activeKey,
  onSelect,
  onNew,
}: Props) {
  const { t } = useI18n()

  return (
    <>
      <PanelBar
        label={t('presets.title')}
        count={total}
        action={
          <button
            type="button"
            className="wb-pane-btn"
            aria-label={t('presets.new')}
            title={t('presets.new')}
            onClick={onNew}
          >
            <PlusIcon size={15} />
          </button>
        }
      />

      <PanelSearch
        value={search}
        onChange={onSearch}
        placeholder={t('presets.search')}
        icon={<SearchIcon size={14} />}
      />

      <div className="wb-pane-scroll configuration-list">
        {loading ? (
          <div className="wb-blank">
            <Spinner />
          </div>
        ) : items.length === 0 ? (
          <p className="wb-pane-empty">
            {searching ? t('presets.emptyFiltered') : t('presets.emptyTitle')}
          </p>
        ) : (
          <>
            {items.map((preset) => {
              const active = preset.key === activeKey
              return (
                <button
                  key={preset.id}
                  type="button"
                  className={`wb-row${active ? ' wb-row-on' : ''}`}
                  onClick={() => onSelect(preset)}
                  aria-current={active ? 'page' : undefined}
                  title={`${preset.title} · /${preset.key} · ${t(`presets.kind.${preset.kind}`)}`}
                >
                  <span className="wb-row-icon">
                    <KeyIcon size={15} />
                  </span>
                  <span className="wb-row-text">
                    <span className="wb-row-title">
                      <span className="wb-row-name">{preset.title}</span>
                      <span className="configuration-row-meta">/{preset.key}</span>
                    </span>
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
