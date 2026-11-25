import { useMemo, useState } from 'react'
import { CodeIcon, NotePenIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { DocumentNode } from '@console/types'

// The body of a tab that has not been given anything yet: the pages there are, to pick from.
//
// It is a list rather than a tree on purpose — the tree is on the left when somebody is looking at
// pages, and here they are choosing one thing to work on beside a conversation. Two levels of
// nesting in a 480px column would be an outline nobody can read, so a page says where it sits in
// words instead.
export default function PagePicker({
  pages,
  loading,
  onPick, error, onRetry,
}: {
  pages: DocumentNode[]
  error?: unknown
  onRetry?: () => void
  loading: boolean
  onPick: (slug: string) => void
}) {
  const { t, errorText } = useI18n()
  const [query, setQuery] = useState('')

  const shown = useMemo(() => {
    const needle = query.trim().toLowerCase()
    if (!needle) return pages
    return pages.filter((page) => page.title.toLowerCase().includes(needle))
  }, [pages, query])

  return (
    <div className="wb-pagepick">
      <label className="wb-pagepick-search">
        <SearchIcon size={13} />
        <input
          value={query}
          placeholder={t('artifacts.searchPages')}
          aria-label={t('artifacts.searchPages')}
          onChange={(event) => setQuery(event.target.value)}
        />
      </label>
      {loading ? <p className="wb-pagepick-empty">{t('docs.loading')}</p> : null}
      {error ? <div role="alert">{errorText(error)}{onRetry ? <button type="button" onClick={onRetry}>{t('workbench.loadRetry')}</button> : null}</div> : null}
      {!loading && !error && pages.length === 0 ? (
        <p className="wb-pagepick-empty">{t('docs.empty')}</p>
      ) : null}
      {!loading && pages.length > 0 ? (
        <div className="wb-pagepick-list">
          {shown.map((page) => (
            <button
              key={page.id}
              type="button"
              className="wb-pagepick-row"
              onClick={() => onPick(page.id)}
            >
              {page.format === 'html' ? <CodeIcon size={14} /> : <NotePenIcon size={14} />}
              <span className="wb-pagepick-title">{page.title || t('docs.untitled')}</span>
            </button>
          ))}
          {shown.length === 0 ? <p className="wb-pagepick-empty">{t('artifacts.noMatch')}</p> : null}
        </div>
      ) : null}
    </div>
  )
}
