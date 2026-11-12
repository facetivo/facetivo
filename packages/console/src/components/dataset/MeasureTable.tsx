import { ChevronRightIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Field, IconButton, Input, Select, cn } from '@console/components/ui'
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
              <th>{t('datasets.measureExpression')}</th>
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
                    <input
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
                  <input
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
                  <IconButton label={t('datasets.remove')} onClick={() => onRemove(index)}>
                    <TrashIcon size={13} />
                  </IconButton>
                </td>
              </tr>,

              expanded === index ? (
                <tr key={`detail-${index}`} className="row-detail">
                  <td colSpan={3}>
                    <div className="row-detail-grid">
                      <Field label={t('datasets.tags')} htmlFor={`measure-tags-${index}`}>
                        <Input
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

                      <Field label={t('datasets.measureFormat')} hint={t('datasets.measureFormatHint')}>
                        <Select
                          value={measure.format?.unit ?? 'none'}
                          onChange={(event) => {
                            const { scale: _scale, ...format } = measure.format ?? {}
                            onChange(index, { format: { ...format, unit: event.target.value as NonNullable<DatasetMeasure['format']>['unit'] } })
                          }}
                        >
                          <option value="none">{t('dashboards.formatPlain')}</option>
                          <option value="currency">{t('dashboards.formatCurrency')}</option>
                          <option value="percent">{t('dashboards.formatPercent')}</option>
                          <option value="pp">{t('datasets.formatPP')}</option>
                          <option value="short">{t('dashboards.formatShort')}</option>
                          <option value="bytes">{t('dashboards.formatBytes')}</option>
                          <option value="duration">{t('dashboards.formatDuration')}</option>
                          <option value="scientific">{t('dashboards.formatScientific')}</option>
                        </Select>
                      </Field>
                      <Field label={t('dashboards.formatDecimals')}>
                        <Input type="number" min={0} max={6} value={measure.format?.decimals ?? ''}
                          onChange={(event) => onChange(index, { format: { ...measure.format, decimals: event.target.value === '' ? undefined : Number(event.target.value) } })} />
                      </Field>
                      {measure.format?.unit === 'currency' ? <Field label={t('dashboards.formatCurrencyCode')}>
                        <Input value={measure.format.currency ?? 'USD'} maxLength={3}
                          onChange={(event) => onChange(index, { format: { ...measure.format, currency: event.target.value.toUpperCase() } })} />
                      </Field> : null}
                      {measure.format?.unit === 'percent' || measure.format?.unit === 'pp' ? <Field label={t('datasets.formatScale')}>
                        <Select value={measure.format.scale ?? 'percent'}
                          onChange={(event) => onChange(index, { format: { ...measure.format, scale: event.target.value as 'ratio' | 'percent' } })}>
                          <option value="percent">{t('datasets.formatScalePercent')}</option>
                          <option value="ratio">{t('datasets.formatScaleRatio')}</option>
                        </Select>
                      </Field> : null}
                      <Field label={t('datasets.formatFixed')}>
                        <Select value={measure.format?.fixedDecimals ? 'yes' : 'no'}
                          onChange={(event) => onChange(index, { format: { ...measure.format, fixedDecimals: event.target.value === 'yes' } })}>
                          <option value="no">{t('datasets.formatTrim')}</option>
                          <option value="yes">{t('datasets.formatKeep')}</option>
                        </Select>
                      </Field>
                      <Field label={t('datasets.formatSign')}>
                        <Select value={measure.format?.sign ?? 'auto'}
                          onChange={(event) => onChange(index, { format: { ...measure.format, sign: event.target.value as 'auto' | 'always' } })}>
                          <option value="auto">{t('datasets.formatSignAuto')}</option>
                          <option value="always">{t('datasets.formatSignAlways')}</option>
                        </Select>
                      </Field>
                      <Field label={t('datasets.formatDirection')}>
                        <Select value={measure.format?.direction ?? ''}
                          onChange={(event) => onChange(index, { format: { ...measure.format, direction: event.target.value === '' ? undefined : event.target.value as 'increaseGood' | 'decreaseGood' } })}>
                          <option value="">{t('datasets.formatNeutral')}</option>
                          <option value="increaseGood">{t('datasets.formatIncreaseGood')}</option>
                          <option value="decreaseGood">{t('datasets.formatDecreaseGood')}</option>
                        </Select>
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
                        <Input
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
                          <textarea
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
                <button type="button" className="table-add" onClick={onAdd}>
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
