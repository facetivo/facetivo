import { EyeIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Drawer, Field, IconButton, Input, cn } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type { DatasetMeasure } from '@console/types'
import { expressionProblem, nameProblem } from '../../../lib/validation'
import { ContentLanguageTabs } from './ContentLanguageTabs'
import './column-table.css'

export function MeasureTable({
  measures,
  legacyMeasures,
  disabled = false,
  expanded,
  contentLocale,
  defaultLocale,
  onChange,
  onContentLocale,
  onExpand,
  onAdd,
  onRemove,
}: {
  measures: DatasetMeasure[]
  legacyMeasures?: DatasetMeasure[]
  disabled?: boolean
  expanded: number | null
  contentLocale: Locale
  defaultLocale: Locale
  onChange: (index: number, patch: Partial<DatasetMeasure>) => void
  onContentLocale: (next: Locale) => void
  onExpand: (index: number | null) => void
  onAdd: () => void
  onRemove: (index: number) => void
}) {
  const { t } = useI18n()
  const measure = expanded === null ? undefined : measures[expanded]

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
                    <button
                      type="button"
                      className="row-expand"
                      aria-haspopup="dialog"
                      aria-label={t('datasets.measureProperties')}
                      onClick={() => onExpand(expanded === index ? null : index)}
                    >
                      <EyeIcon size={13} />
                    </button>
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
                  <input disabled={disabled}
                    className={cn('cell-input mono', expressionIssue && 'cell-input-invalid')}
                    value={measure.expression}
                    placeholder="SUM(amount)"
                    title={expressionIssue ? t(expressionIssue) : measure.expression}
                    onChange={(event) => onChange(index, { expression: event.target.value })}
                    spellCheck={false}
                  />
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
      {measure && expanded !== null ? <Drawer open insideDialog onClose={() => onExpand(null)}
        title={t('datasets.measureProperties')} description={measure.name}>
        <div className="column-inspector-form">
          <Field label={t('datasets.measureExpression')} htmlFor={`measure-expression-${expanded}`}>
            <textarea id={`measure-expression-${expanded}`} className="text-area mono" rows={4}
              value={measure.expression} disabled={disabled} spellCheck={false}
              onChange={event => onChange(expanded, { expression: event.target.value })} />
          </Field>
          {legacyMeasures?.some((one) => one.name === measure.name) ? <div className="span-2">
            <label className="settings-check">
              <input type="checkbox" checked={Boolean(measure.bindExpression)} disabled={disabled}
                onChange={(event) => onChange(expanded, { bindExpression: event.target.checked })} />
              {t('datasets.measureBindLegacy')}
            </label>
            <p className="field-hint">{t('datasets.measureBindingHint')}</p>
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

          {/* Which language the name and the description below are written in.
              Below the tags because those read the same in every language. */}
          <ContentLanguageTabs
            value={contentLocale}
            defaultLocale={defaultLocale}
            onChange={onContentLocale}
            written={(language) =>
              Boolean(
                measure.labels?.[language]?.trim() ||
                  measure.description?.[language]?.trim(),
              )
            }
          />

          {/* What a reader sees over the number. A measure is selected under its name
              as often as a column is, so it needs the same answer. */}
          <Field
            label={t('datasets.displayName')}
            htmlFor={`measure-label-${contentLocale}-${expanded}`}
          >
            <Input disabled={disabled}
              id={`measure-label-${contentLocale}-${expanded}`}
              value={measure.labels?.[contentLocale] ?? ''}
              placeholder={measure.name}
              onChange={(event) =>
                onChange(expanded, {
                  labels: { ...measure.labels, [contentLocale]: event.target.value },
                })
              }
              spellCheck={false}
            />
          </Field>

          <div className="span-2">
            <Field
              label={t('datasets.measureDescription')}
              htmlFor={`measure-description-${contentLocale}-${expanded}`}
            >
              <textarea disabled={disabled}
                id={`measure-description-${contentLocale}-${expanded}`}
                className="text-area"
                rows={2}
                value={measure.description?.[contentLocale] ?? ''}
                onChange={(event) =>
                  onChange(expanded, {
                    description: {
                      ...measure.description,
                      [contentLocale]: event.target.value,
                    },
                  })
                }
                spellCheck={false}
              />
            </Field>
          </div>
        </div>
      </Drawer> : null}
    </div>
  )
}
