import { useMemo, useState } from 'react'
import { Button, Combobox, Field, Select } from '@console/components/ui'
import { useI18n, type MessageKey } from '@console/i18n'
import { catalogs, locales } from '@console/i18n/locales'
import type { DatasetColumn, DatasetMeasure, DatasetSQLCapability } from '@console/types'
import { aggregateSQL, aggregationLabel, aggregations, fieldAggregations, fieldChoice, formulaFields, measurePercentile, percentileName } from '../fields/aggregations'
import { comparisons, comparisonsFor, comparisonType, comparisonValue, type Comparison } from '../fields/conditions'
import { ComparisonValue } from './ComparisonValue'
import { fieldDisplayName, quoteFieldName } from '../fields/fieldMetadata'
import './expression-builder.css'

const predicates: Record<string, MessageKey> = {
  'IS NOT NULL': 'datasets.formulaPresent', 'IS NULL': 'datasets.formulaMissing',
  '> 0': 'datasets.formulaPositive', '= TRUE': 'datasets.formulaTrue', '= FALSE': 'datasets.formulaFalse',
  "<> ''": 'datasets.formulaNonempty',
}

export type Formula = { name: string; expression: string; labels: Record<string, string> }

export function ExpressionBuilder({ columns, defaultLocale, percentiles, functions, disabled, measures = [], occupied, local,
  kind, expression, onApply }: {
  columns: DatasetColumn[]
  defaultLocale: string
  percentiles?: boolean
  functions?: DatasetSQLCapability[]
  local?: boolean
  disabled?: boolean
  measures?: DatasetMeasure[]
  occupied: string[]
  kind: 'measure' | 'metric' | 'filter'
  expression?: string
  onApply: (value: Formula) => void
}) {
  const { locale, t } = useI18n()
  const filter = kind === 'filter'
  const [field, setField] = useState('')
  const [operation, setOperation] = useState('')
  const [value, setValue] = useState('')
  const fields = useMemo(() => formulaFields(columns, filter ? 'filterable' : 'aggregatable')
    .filter(({ column }) => filter || !local && (!functions || fieldAggregations(column.dataType === 'number', functions).length)),
  [columns, filter, functions, local])
  const metric = !filter && measures.find((one) => field === `measure:${one.name}`)
  const node = fields.find((one) => field === one.path)
  const source = filter ? node ?? fields[0] : node
  const type = source?.column.dataType
  const inputType = source && comparisonType(source.column)
  const operations = filter
    ? ['IS NOT NULL', 'IS NULL', ...(type === 'boolean' ? ['= TRUE', '= FALSE'] : inputType === 'number' ? ['> 0'] : inputType === 'text' ? ["<> ''"] : []),
      ...(inputType && type !== 'boolean' ? comparisonsFor(inputType) : [])]
    : functions ? fieldAggregations(type === 'number', functions) : aggregations(type === 'number', Boolean(percentiles))
  const chooseAggregation = kind === 'measure' && Boolean(source)
  const fn = operations.includes(operation) ? operation : chooseAggregation ? '' : operations[0]
  const conditionLabel = (one: string) => comparisons[one as Comparison]?.label ?? predicates[one]
  const operationLabel = (one: string) => filter ? t(conditionLabel(one)) : aggregationLabel(one, t)
  const comparison = filter && comparisons[fn as Comparison]
  const literal = inputType && comparisonValue(inputType, value)
  const options = [
    ...(!filter ? [{ value: '', label: t('datasets.formulaCount') }] : []),
    ...fields.map((one) => fieldChoice(one, defaultLocale, locale)),
    ...(filter ? [] : measures.map((one) => ({ value: `measure:${one.name}`, keywords: one.name,
      label: `${t('datasets.fieldMeasure')} · ${fieldDisplayName(one, defaultLocale, locale)}` }))),
  ]
  const sql = metric ? quoteFieldName(metric.name) : !source ? 'COUNT(*)'
    : comparison ? (literal ? `${source.sql} ${comparison.sql} ${literal.sql}` : '')
    : filter ? `${source.sql} ${fn}` : fn ? aggregateSQL(fn, source.sql) : ''
  const apply = () => {
    const share = measurePercentile(fn)
    const prefix = share ? percentileName(share) : filter ? 'filter' : fn
    const base = metric ? metric.name : source ? `${prefix}_${source.path}` : 'row_count'
    const stem = base.toLowerCase().replace(/[^a-z0-9_]+/g, '_').replace(/_+$/g, '').slice(0, 55) || 'metric'
    const taken = new Set(occupied.map((one) => one.trim().toLowerCase()))
    let name = stem
    for (let i = 2; taken.has(name); i++) name = `${stem}_${i}`
    const labels = Object.fromEntries(locales.map((language) => {
      const messages = catalogs[language].messages
      const op = filter ? messages[conditionLabel(fn)] : aggregationLabel(fn, (key) => messages[key])
      const label = metric ? fieldDisplayName(metric, defaultLocale, language) : source
        ? `${op} · ${fieldDisplayName(source.column, defaultLocale, language)}` : messages['dashboards.rowCount']
      return [language, Array.from(label).slice(0, 80).join('')]
    }))
    onApply({ name, expression: sql, labels })
  }
  return <details className="dataset-expression-builder">
    <summary>{t(kind === 'measure' ? 'datasets.buildMeasure' : 'datasets.buildExpression')}</summary>
    {options.length ? <div className="dataset-expression-options">
      <Field label={t('datasets.formulaField')}>
        <Combobox value={metric ? field : source?.path ?? ''} options={options} disabled={disabled}
          onChange={(value) => { setField(value); setOperation(''); setValue('') }} />
      </Field>
      {source ? <Field label={t(filter ? 'datasets.formulaCondition' : 'dashboards.aggregate')}>
        <Select value={fn} disabled={disabled} onChange={(event) => setOperation(event.target.value)}>
          {chooseAggregation && !fn ? <option value="" disabled>{t('datasets.chooseAggregation')}</option> : null}
          {operations.map((one) => <option key={one} value={one}>{operationLabel(one)}</option>)}
        </Select>
      </Field> : null}
      {comparison && inputType ? <ComparisonValue type={inputType} value={value} disabled={disabled} onChange={setValue} /> : null}
      <div className="dataset-expression-result">
        {sql ? <code aria-label={t('datasets.formulaPreview')}>{sql}</code> : null}
        <Button type="button" size="sm" disabled={disabled || !sql || sql === expression} onClick={apply}>
          {t(kind === 'measure' ? 'datasets.formulaGenerate' : expression?.trim() ? 'datasets.formulaSwap' : 'datasets.formulaApply')}
        </Button>
      </div>
    </div> : <p className="field-hint">{t('datasets.formulaEmpty')}</p>}
  </details>
}
