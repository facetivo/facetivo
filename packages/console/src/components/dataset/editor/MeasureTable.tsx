import { useState } from 'react'
import { PencilIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Drawer, Field, IconButton, InfoTip, Input, cn } from '@console/components/ui'
import { ResourceSearch } from '@console/components/ResourceSearch'
import { CodeField } from '@console/components/editor/CodeField'
import { useI18n } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type { DatasetMeasure } from '@console/types'
import { expressionProblem, nameProblem } from '../../../lib/validation'
import { fieldDescription, fieldDisplayName, measureMatches } from '../fields/fieldMetadata'
import { DatasetFieldContent } from './DatasetFieldContent'
import './column-table.css'

export function MeasureTable({
  measures,
  legacyMeasures,
  disabled = false,
  expanded,
  defaultLocale,
  onChange,
  onExpand,
  onAdd,
  onRemove,
}: {
  measures: DatasetMeasure[]
  legacyMeasures?: DatasetMeasure[]
  disabled?: boolean
  expanded: number | null
  defaultLocale: Locale
  onChange: (index: number, patch: Partial<DatasetMeasure>) => void
  onExpand: (index: number | null) => void
  onAdd: () => void
  onRemove: (index: number) => void
}) {
  const { t, locale } = useI18n()
  const [search, setSearch] = useState('')
  // Keep the focused row available if editing its name stops matching the search.
  const [focused, setFocused] = useState<number>()
  const visible = measures.map((item, index) => ({ item, index })).filter(({ item, index }) =>
    index === focused || index === expanded || measureMatches(item, search, locale))
  const measure = expanded === null ? undefined : measures[expanded]
  const measureIssue = measure?.expression.trim() ? expressionProblem(measure.expression) : ''

  return <>
    <div className="dataset-toolbar">
      {measures.length ? <ResourceSearch label={t('datasets.searchMeasures')} value={search}
        onChange={value => { setSearch(value); setFocused(undefined) }} /> : null}
      <span className="dataset-toolbar-actions">
        {measures.length ? <span className="field-hint" role="status">{visible.length} / {measures.length}</span> : null}
        <IconButton type="button" label={t('datasets.addMeasure')} onClick={() => { setSearch(''); onAdd() }} disabled={disabled}>
          <PlusIcon size={16} />
        </IconButton>
      </span>
    </div>
    <div className="table-card dataset-grid">
      <div className="table-scroll">
        <table className="table table-columns table-measures">
          <thead>
            <tr>
              <th>{t('datasets.measureName')}</th>
              <th title={t('datasets.measureBindingHint')}>{t('datasets.measureExpression')}</th>
              <th className="col-action" />
            </tr>
          </thead>
          <tbody>
            {visible.length === 0 ? (
              <tr>
                <td colSpan={3} className="table-empty">
                  {t(measures.length ? 'common.nothingMatches' : 'datasets.measuresEmpty')}
                </td>
              </tr>
            ) : null}

            {visible.map(({ item: measure, index }) => {
              const display = fieldDisplayName(measure, defaultLocale, locale)
              const description = fieldDescription(measure.description, defaultLocale, locale)
              // A problem is only shown once there is something to be wrong about: a row somebody
              // just added is empty on purpose, and marking it red would be scolding them for
              // starting. Format problems appear as they are typed.
              const nameIssue = measure.name.trim() ? nameProblem(measure.name, measures.some(
                (other) => other !== measure && other.name.trim().toLowerCase() === measure.name.trim().toLowerCase(),
              )) : ''
              const expressionIssue = measure.expression.trim() ? expressionProblem(measure.expression) : ''
              return <tr key={index} data-open={expanded === index}>
                <td>
                  {display && display !== measure.name ? <span className="measure-label" title={description || display}>{display}</span> : null}
                  <div className="cell-row">
                    <input disabled={disabled}
                      className={cn('cell-input', nameIssue && 'cell-input-invalid')}
                      autoFocus={!measure.name && index === measures.length - 1}
                      value={measure.name} aria-label={t('datasets.measureName')}
                      onFocus={() => setFocused(index)} onBlur={() => setFocused(undefined)}
                      placeholder={t('datasets.measureName')}
                      title={nameIssue ? t(nameIssue) : measure.name}
                      onChange={(event) => onChange(index, { name: event.target.value })}
                      spellCheck={false}
                    />
                  </div>
                  {nameIssue ? <p className="cell-error">{t(nameIssue)}</p> : null}
                </td>
                <td>
                  <button type="button" className={cn('measure-expression-preview', expressionIssue && 'cell-input-invalid')}
                    aria-haspopup="dialog" aria-label={measure.name ? `${t('datasets.measureProperties')} · ${measure.name}` : t('datasets.measureProperties')}
                    title={expressionIssue ? t(expressionIssue) : measure.expression}
                    onClick={() => onExpand(index)}>
                    {disabled ? null : <PencilIcon size={13} />}
                    <span className="mono" data-empty={!measure.expression || undefined}>{measure.expression || t('datasets.enterExpression')}</span>
                  </button>
                  {expressionIssue ? <p className="cell-error">{t(expressionIssue)}</p> : null}
                </td>
                <td className="col-action">
                  <IconButton type="button" className="dataset-remove" hint={t('datasets.remove')}
                    label={measure.name ? `${t('datasets.remove')} · ${measure.name}` : t('datasets.remove')}
                    onClick={() => onRemove(index)} disabled={disabled}>
                    <TrashIcon size={16} />
                  </IconButton>
                </td>
              </tr>
            })}
          </tbody>
        </table>
      </div>
      {measure && expanded !== null ? <Drawer open insideDialog size="lg" onClose={() => onExpand(null)}
        title={t('datasets.measureProperties')} description={measure.name}>
        <div className="column-inspector-form">
          <div className="span-2">
            <Field label={t('datasets.measureExpression')} htmlFor={`measure-expression-${expanded}`}
              error={measureIssue ? t(measureIssue) : undefined}>
              <CodeField id={`measure-expression-${expanded}`} label={t('datasets.measureExpression')} language="sql"
                value={measure.expression} readOnly={disabled} placeholder={t('datasets.enterExpression')}
                onChange={(expression) => onChange(expanded, { expression })} />
            </Field>
          </div>
          {legacyMeasures?.some((one) => one.name === measure.name) ? <div className="span-2 heading-with-info">
            <label className="settings-check">
              <input type="checkbox" checked={Boolean(measure.bindExpression)} disabled={disabled}
                onChange={(event) => onChange(expanded, { bindExpression: event.target.checked })} />
              {t('datasets.measureBindLegacy')}
            </label>
            <InfoTip label={t('datasets.measureBindLegacy')}>{t('datasets.measureBindingHint')}</InfoTip>
          </div> : null}
          <Field label={t('datasets.tags')} htmlFor={`measure-tags-${expanded}`}>
            <Input disabled={disabled}
              id={`measure-tags-${expanded}`}
              value={(measure.tags ?? []).join(', ')}
              placeholder="revenue, core"
              onChange={(event) =>
                onChange(expanded, {
                  tags: event.target.value
                    .split(',')
                    .map((tag) => tag.trim())
                    .filter(Boolean),
                })
              }
              spellCheck={false}
            />
          </Field>

          <DatasetFieldContent name={measure.name} labels={measure.labels} description={measure.description}
            descriptionLabel="datasets.measureDescription" defaultLocale={defaultLocale}
            onChange={(patch) => onChange(expanded, patch)} disabled={disabled} />
        </div>
      </Drawer> : null}
    </div>
  </>
}
