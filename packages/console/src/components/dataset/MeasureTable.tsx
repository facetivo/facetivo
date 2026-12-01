import { ChevronRightIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Field, IconButton, Input, cn } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type { DatasetMeasure } from '@console/types'
import { expressionProblem, nameProblem } from '../../lib/validation'
import { ContentLanguageTabs } from './ContentLanguageTabs'

/**
 * A dataset's measures.
 *
 * Same shape as the columns: the row is the summary — the name a question uses and the expression
 * the engine runs — and it opens to the tags and the description, which are what let a reader pick
 * the right measure without reading SQL.
 */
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
              return [
              <tr key={index} data-open={expanded === index}>
                <td>
                  <div className="cell-row">
                    <button
                      type="button"
                      className="row-expand"
                      aria-expanded={expanded === index}
                      aria-label={t('datasets.measureProperties')}
                      onClick={() => onExpand(expanded === index ? null : index)}
                    >
                      <ChevronRightIcon size={13} />
                    </button>
                    <input disabled={disabled}
                      className={cn('cell-input', nameIssue && 'cell-input-invalid')}
                      autoFocus={!measure.name && index === measures.length - 1}
                      value={measure.name}
                      placeholder="revenue"
                      title={nameIssue ? t(nameIssue) : undefined}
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
                    title={expressionIssue ? t(expressionIssue) : undefined}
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
              </tr>,

              expanded === index ? (
                <tr key={`detail-${index}`} className="row-detail">
                  <td colSpan={3}>
                    <div className="row-detail-grid">
                      {legacyMeasures?.some((one) => one.name === measure.name) ? <div className="span-2">
                        <label className="settings-check">
                          <input type="checkbox" checked={Boolean(measure.bindExpression)} disabled={disabled}
                            onChange={(event) => onChange(index, { bindExpression: event.target.checked })} />
                          {t('datasets.measureBindLegacy')}
                        </label>
                        <p className="field-hint">{t('datasets.measureBindingHint')}</p>
                      </div> : null}
                      <Field label={t('datasets.tags')} htmlFor={`measure-tags-${index}`}>
                        <Input disabled={disabled}
                          id={`measure-tags-${index}`}
                          value={(measure.tags ?? []).join(', ')}
                          placeholder="revenue, core"
                          onChange={(event) =>
                            onChange(index, {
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
                        htmlFor={`measure-label-${contentLocale}-${index}`}
                      >
                        <Input disabled={disabled}
                          id={`measure-label-${contentLocale}-${index}`}
                          value={measure.labels?.[contentLocale] ?? ''}
                          placeholder={measure.name}
                          onChange={(event) =>
                            onChange(index, {
                              labels: { ...measure.labels, [contentLocale]: event.target.value },
                            })
                          }
                          spellCheck={false}
                        />
                      </Field>

                      <div className="span-2">
                        <Field
                          label={t('datasets.measureDescription')}
                          htmlFor={`measure-description-${contentLocale}-${index}`}
                        >
                          <textarea disabled={disabled}
                            id={`measure-description-${contentLocale}-${index}`}
                            className="text-area"
                            rows={2}
                            value={measure.description?.[contentLocale] ?? ''}
                            onChange={(event) =>
                              onChange(index, {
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
                  </td>
                </tr>
              ) : null,
            ]})}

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
    </div>
  )
}
