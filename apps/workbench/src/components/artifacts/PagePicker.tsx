import { useMemo, useState } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import { CodeIcon, DashboardIcon, NotePenIcon, SearchIcon } from '@console/components/icons'
import { PanelSearch } from '../../pages/shell/Pane'
import { useI18n } from '@console/i18n'
import type { DashboardSummary, DocumentNode } from '@console/types'
import type { ArtifactReference } from '../../pages/chat/artifacts/artifactReference'

/** Pick a document or dashboard to work on beside the conversation. */
export default function PagePicker({ documents, dashboards, onPick }: {
  documents: UseQueryResult<DocumentNode[]>
  dashboards: UseQueryResult<DashboardSummary[]>
  onPick: (artifact: ArtifactReference) => void
}) {
  const { t, errorText, locale } = useI18n()
  const [query, setQuery] = useState('')
  const shown = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase(locale)
    const matches = (title: string) => title.toLocaleLowerCase(locale).includes(needle)
    return [
      ...(documents.data ?? []).filter((page) => matches(page.title) || matches(page.slug)).map((page) => ({
        kind: 'document' as const, id: page.id, title: page.title || t('docs.untitled'),
        Icon: page.format === 'html' ? CodeIcon : NotePenIcon,
      })),
      ...(dashboards.data ?? []).filter((board) => matches(board.name)).map((board) => ({
        kind: 'dashboard' as const, id: board.id, title: board.name || t('dashboards.untitled'), Icon: DashboardIcon,
      })),
    ].sort((left, right) => left.title.localeCompare(right.title, locale))
  }, [documents.data, dashboards.data, locale, query, t])
  const loading = documents.isPending || dashboards.isPending

  return (
    <div className="wb-pagepick">
      <PanelSearch value={query} onChange={setQuery} placeholder={t('artifacts.search')} icon={<SearchIcon size={15} />} />
      {loading ? <p className="wb-pagepick-empty">{t('docs.loading')}</p> : null}
      {[documents, dashboards].map((source, index) => source.isError
        ? <div key={index} role="alert">{errorText(source.error)}
          <button type="button" onClick={() => void source.refetch()}>{t('workbench.loadRetry')}</button></div> : null)}
      {!loading && !documents.isError && !dashboards.isError && !shown.length
        ? <p className="wb-pagepick-empty">{t(query.trim() ? 'artifacts.noMatch' : 'artifacts.empty')}</p> : null}
      {shown.length > 0 ? (
        <div className="wb-pagepick-list">
          {shown.map(({ id, kind, title, Icon }) => (
            <button
              key={`${kind}:${id}`}
              type="button"
              className="wb-pagepick-row"
              title={title}
              aria-label={`${title} · ${t(kind === 'dashboard' ? 'artifacts.dashboard' : 'artifacts.document')}`}
              onClick={() => onPick({ id, kind })}
            >
              <Icon size={14} aria-hidden="true" />
              <span className="wb-pagepick-title">{title}</span>
            </button>
          ))}
        </div>
      ) : null}
    </div>
  )
}
