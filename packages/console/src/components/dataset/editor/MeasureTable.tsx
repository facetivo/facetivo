import { EyeIcon, PencilIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Drawer, Field, IconButton, InfoTip, Input, cn } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { useI18n } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type { DatasetMeasure } from '@console/types'
import { expressionProblem, nameProblem } from '../../../lib/validation'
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
  const { t } = useI18n()
  const measure = expanded === null ? undefined : measures[expanded]
  const measureIssue = measure?.expression.trim() ? expressionProblem(measure.expression) : ''

  return (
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
            {measures.length === 0 ? (
              <tr>
                <td colSpan={3} className="table-empty">
                  {t('datasets.measuresEmpty')}
                </td>
              </tr>
            ) : null}

            {measures.map((measure, index) => {
              // A problem is only shown once there is something to be wrong about: a row somebody
              // just added is empty on purpose, and marking it red would be scolding them for
              // starting. Format problems appear as they are typed.
              const nameIssue = measure.name.trim() ? nameProblem(measure.name, measures.some(
                (other) => other !== measure && other.name.trim().toLowerCase() === measure.name.trim().toLowerCase(),
              )) : ''
              const expressionIssue = measure.expression.trim() ? expressionProblem(measure.expression) : ''
              return <tr key={index} data-open={expanded === index}>
                <td>
                  <div className="cell-row">
                    <input disabled={disabled}
                      className={cn('cell-input', nameIssue && 'cell-input-invalid')}
                      autoFocus={!measure.name && index === measures.length - 1}
                      value={measure.name}
                      placeholder="revenue"
                      title={nameIssue ? t(nameIssue) : measure.name}
                      onChange={(event) => onChange(index, { name: event.target.value })}
                      spellCheck={false}
                    />
                  </div>
                  {nameIssue ? <p className="cell-error">{t(nameIssue)}</p> : null}
                </td>
                <td>
                  <button type="button" className={cn('measure-expression-preview', expressionIssue && 'cell-input-invalid')}
                    aria-haspopup="dialog" aria-label={t('datasets.measureProperties')}
                    title={expressionIssue ? t(expressionIssue) : measure.expression}
                    onClick={() => onExpand(index)}>
                    {disabled ? <EyeIcon size={13} /> : <PencilIcon size={13} />}
                    <span className="mono" data-empty={!measure.expression || undefined}>{measure.expression || 'SUM(amount)'}</span>
                  </button>
                  {expressionIssue ? <p className="cell-error">{t(expressionIssue)}</p> : null}
                </td>
                <td className="col-action">
                  <IconButton label={t('datasets.remove')} onClick={() => onRemove(index)} disabled={disabled}>
                    <TrashIcon size={13} />
                  </IconButton>
                </td>
              </tr>
            })}
            <tr>
              <td colSpan={3} className="table-add-cell">
                <button type="button" className="table-add" onClick={onAdd} disabled={disabled}>
                  <PlusIcon size={13} />
                  {t('datasets.addMeasure')}
                </button>
              </td>
            </tr>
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
                value={measure.expression} readOnly={disabled} placeholder="SUM(amount)"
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
  )
}
