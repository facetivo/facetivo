import { useState } from 'react'
import { Button, Input, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { filterValueLabel } from '@console/components/dataset/fields/conditions'
import { useColumnValues } from '../model/useColumnValues'

export function DashboardFilterValues({ home, dataset, field, fieldType, selected, multiple, label, onApply }: {
  home: string
  dataset: string
  field: string
  fieldType?: string
  selected: string[]
  multiple: boolean
  label?: string
  onApply: (values: string[]) => void
}) {
  const { t, locale, errorText } = useI18n()
  const searchable = fieldType === 'text'
  const [draft, setDraft] = useState(() => multiple ? selected : selected.slice(0, 1))
  const [search, setSearch] = useState('')
  const query = useColumnValues(home, dataset, field, true, searchable ? search : '')
  const loading = query.isPending || query.settling
  const error = !query.settling && query.error ? errorText(query.error) : undefined
  const term = search.trim().toLocaleLowerCase(locale)
  // Keep result rows anchored while checking values. Only append selections
  // from other searches or pages when they are absent from these results.
  const matching = (value: string) => value.toLocaleLowerCase(locale).includes(term)
  const results = query.settling ? query.values.filter(matching) : query.values
  const matches = [...new Set([...results, ...selected.filter(matching), ...draft.filter(matching)])]

  return <>
    <div className="wb-dashboard-dimension-content">
      {label ? <div className="wb-dashboard-dimension-name" title={label}>{label}</div> : null}
      {searchable ? <Input data-autofocus aria-label={t('dashboards.filterSearchValues')}
        placeholder={t('dashboards.filterSearchValues')}
        value={search} onChange={(event) => setSearch(event.target.value)} /> : null}
      {loading ? <div role="status" aria-label={t('dashboards.filterLoadingValues')}><Spinner /></div> : null}
      {error ? <div>
        <p className="field-error" role="alert">{error}</p>
        <Button size="sm" onClick={() => void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())}>{t('common.retry')}</Button>
      </div> : null}
      {matches.length ? <div className="wb-dashboard-filter-options wb-dashboard-dimension-options">
        {matches.map((value) => {
          const text = filterValueLabel(value, fieldType, t)
          return <label className="dashboard-field" key={value}>
            <input type={multiple ? 'checkbox' : 'radio'} name={multiple ? undefined : 'dashboard-filter-value'}
              checked={draft.includes(value)} onChange={(event) => {
                const checked = event.currentTarget.checked
                if (!multiple) {
                  setDraft([value])
                  return
                }
                setDraft((current) => checked ? [...current, value] : current.filter((entry) => entry !== value))
              }} />
            <span title={text}>{text}</span>
          </label>
        })}
      </div> : !loading && !error ? <p className="muted">{t(term ? 'common.nothingMatches' : 'dashboards.filterNoValues')}</p> : null}
      {query.hasNextPage && !loading && !error ? <div><Button type="button" size="sm" loading={query.isFetchingNextPage}
        onClick={() => void query.fetchNextPage({ cancelRefetch: false })}>{t('common.loadMore')}</Button></div> : null}
    </div>
    <div className="wb-dashboard-dimension-actions">
      <Button size="sm" variant="ghost" onClick={() => setDraft([])} disabled={draft.length === 0}>{t('common.clear')}</Button>
      <Button size="sm" variant="primary" onClick={() => onApply(draft)}>{t('dashboards.apply')}</Button>
    </div>
  </>
}
