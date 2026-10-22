import { ChevronRightIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Field, IconButton, Input } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { catalogs, locales } from '@console/i18n/locales'
import type { DatasetMeasure } from '@console/types'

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
  onChange,
  onExpand,
  onAdd,
  onRemove,
}: {
  measures: DatasetMeasure[]
  expanded: number | null
  onChange: (index: number, patch: Partial<DatasetMeasure>) => void
  onExpand: (index: number | null) => void
  onAdd: () => void
  onRemove: (index: number) => void
}) {
  const { t } = useI18n()

  return (
    <div className="table-card dataset-grid">
      <div className="table-scroll">
        <table className="table table-columns">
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

            {measures.map((measure, index) => [
              <tr key={`${measure.name}-${index}`} data-open={expanded === index}>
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
                      className="cell-input"
                      autoFocus={!measure.name && index === measures.length - 1}
                      value={measure.name}
                      placeholder="revenue"
                      onChange={(event) => onChange(index, { name: event.target.value })}
                      spellCheck={false}
                    />
                  </div>
                </td>
                <td>
                  <input
                    className="cell-input mono"
                    value={measure.expression}
                    placeholder="SUM(amount)"
                    onChange={(event) => onChange(index, { expression: event.target.value })}
                    spellCheck={false}
                  />
                </td>
                <td className="col-action">
                  <IconButton label={t('datasets.remove')} onClick={() => onRemove(index)}>
                    <TrashIcon size={13} />
                  </IconButton>
                </td>
              </tr>,

              expanded === index ? (
                <tr key={`${measure.name}-${index}-detail`} className="row-detail">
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

                      <div className="span-2">
                        <Field
                          label={t('datasets.measureDescription')}
                          htmlFor={`measure-description-${index}`}
                        >
                          <textarea
                            id={`measure-description-${index}`}
                            className="text-area"
                            rows={2}
                            value={measure.description}
                            onChange={(event) =>
                              onChange(index, { description: event.target.value })
                            }
                            spellCheck={false}
                          />
                        </Field>
                      </div>

                      {/* What a reader sees over the number, one field per interface language. A
                          measure is selected under its name as often as a column is, so it needs
                          the same answer. */}
                      {locales.map((language, at) => (
                        <Field
                          key={language}
                          label={`${t('datasets.displayName')} · ${catalogs[language].name}`}
                          htmlFor={`measure-label-${language}-${index}`}
                          hint={at === 0 ? t('datasets.displayNameHint') : undefined}
                        >
                          <Input
                            id={`measure-label-${language}-${index}`}
                            value={measure.labels?.[language] ?? ''}
                            placeholder={measure.name}
                            onChange={(event) =>
                              onChange(index, {
                                labels: { ...measure.labels, [language]: event.target.value },
                              })
                            }
                            spellCheck={false}
                          />
                        </Field>
                      ))}
                    </div>
                  </td>
                </tr>
              ) : null,
            ])}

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
