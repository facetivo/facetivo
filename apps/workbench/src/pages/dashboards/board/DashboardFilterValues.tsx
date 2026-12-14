import { useState } from 'react'
import { Button, Input, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'

export function DashboardFilterValues({ values, selected, multiple, loading, error, onRetry, onMore, fetchingMore, onApply }: {
  values: string[]
  selected: string[]
  multiple: boolean
  loading: boolean
  error?: string
  onRetry: () => void
  onMore?: () => void
  fetchingMore: boolean
  onApply: (values: string[]) => void
}) {
  const { t, locale } = useI18n()
  const [draft, setDraft] = useState(() => multiple ? selected : selected.slice(0, 1))
  const [search, setSearch] = useState('')
  const options = [...new Set([...values, ...selected])]
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = options.filter((value) => value.toLocaleLowerCase(locale).includes(term))

  return <>
    <div className="wb-dashboard-dimension-content">
      {options.length ? <Input data-autofocus aria-label={t(onMore ? 'dashboards.filterSearchLoadedValues' : 'dashboards.filterSearchValues')}
        placeholder={t(onMore ? 'dashboards.filterSearchLoadedValues' : 'dashboards.filterSearchValues')}
        value={search} onChange={(event) => setSearch(event.target.value)} /> : null}
      {loading ? <div role="status" aria-label={t('dashboards.filterLoadingValues')}><Spinner /></div> : null}
      {error ? <div>
        <p className="field-error" role="alert">{error}</p>
        <Button size="sm" onClick={onRetry}>{t('common.retry')}</Button>
      </div> : null}
      {matches.length ? <div className="wb-dashboard-filter-options wb-dashboard-dimension-options">
        {matches.map((value) => <label className="dashboard-field" key={value}>
          <input type={multiple ? 'checkbox' : 'radio'} name={multiple ? undefined : 'dashboard-filter-value'}
            checked={draft.includes(value)} onChange={(event) => {
              const checked = event.currentTarget.checked
              if (!multiple) {
                setDraft([value])
                return
              }
              setDraft((current) => checked ? [...current, value] : current.filter((entry) => entry !== value))
            }} />
          <span title={value}>{value}</span>
        </label>)}
      </div> : !loading && !error ? <p className="muted">{t(term ? 'common.nothingMatches' : 'dashboards.filterNoValues')}</p> : null}
      {onMore && !error ? <div><Button type="button" size="sm" loading={fetchingMore} onClick={onMore}>{t('common.loadMore')}</Button></div> : null}
    </div>
    <div className="wb-dashboard-dimension-actions">
      <Button size="sm" variant="ghost" onClick={() => setDraft([])} disabled={draft.length === 0}>{t('common.clear')}</Button>
      <Button size="sm" variant="primary" onClick={() => onApply(draft)}>{t('dashboards.apply')}</Button>
    </div>
  </>
}
