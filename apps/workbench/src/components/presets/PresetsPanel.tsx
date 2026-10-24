import { useMemo, useState } from 'react'
import { Button, Spinner } from '@console/components/ui'
import { ChevronDownIcon, KeyIcon, PlusIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { Group, Preset } from '@console/types'

interface Props {
  items: Preset[]
  loading: boolean
  activeKey: string | null
  /** The reader's groups, by id: a preset carries a group id and the list has to say the name. */
  spaces: Group[]
  onSelect: (preset: Preset) => void
  onNew: () => void
  onCollapse: () => void
}

/**
 * The presets column, beside the editor — the same master-detail shape the agents page has, because
 * a preset is a piece of writing somebody edits for a while rather than a dialog.
 */
export default function PresetsPanel({
  items,
  loading,
  activeKey,
  spaces,
  onSelect,
  onNew,
  onCollapse,
}: Props) {
  const { t } = useI18n()
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()

  const spaceName = useMemo(() => {
    const map = new Map(spaces.map((group) => [group.id, group.name]))
    return (id?: string) => (id ? (map.get(id) ?? '') : '')
  }, [spaces])

  const shown = useMemo(() => {
    if (!query) return items
    return items.filter((one) => `${one.key} ${one.title}`.toLowerCase().includes(query))
  }, [items, query])

  return (
    <>
      <div className="wb-section-head">
        <button type="button" className="wb-section-title" aria-expanded onClick={onCollapse}>
          <span>{t('presets.title')}</span>
          <ChevronDownIcon size={12} />
        </button>
        <button
          type="button"
          className="ag-panel-new"
          aria-label={t('presets.new')}
          title={t('presets.new')}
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
          placeholder={t('presets.search')}
          aria-label={t('presets.search')}
        />
      </div>

      <div className="wb-panel-scroll ag-list">
        {loading ? (
          <div className="wb-blank">
            <Spinner />
          </div>
        ) : items.length === 0 ? (
          <div className="ag-list-empty">
            <p className="ag-list-empty-title">{t('presets.emptyTitle')}</p>
            <Button variant="secondary" size="sm" icon={<PlusIcon size={13} />} onClick={onNew}>
              {t('presets.new')}
            </Button>
          </div>
        ) : shown.length === 0 ? (
          <p className="wb-nav-empty">{t('presets.emptyFiltered')}</p>
        ) : (
          shown.map((preset) => {
            const active = preset.key === activeKey
            const home = spaceName(preset.groupId)
            return (
              <button
                key={preset.id}
                type="button"
                className={`ag-row${active ? ' ag-row-active' : ''}`}
                onClick={() => onSelect(preset)}
                aria-current={active ? 'page' : undefined}
              >
                <span className="ag-row-icon">
                  <KeyIcon size={15} />
                </span>
                <span className="ag-row-text">
                  <span className="ag-row-title">
                    <span className="ag-row-name">{preset.title}</span>
                  </span>
                  <span className="ag-row-meta">
                    /{preset.key} · {t(`presets.kind.${preset.kind}`)}
                    {home ? ` · ${home}` : ''}
                  </span>
                </span>
              </button>
            )
          })
        )}
      </div>
    </>
  )
}
