import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, Combobox, Field, IconButton, Input, Modal, Select, Spinner } from '@console/components/ui'
import { ArrowUpRightIcon, CloseIcon, CopyIcon, DashboardIcon, FunnelIcon, NotePenIcon, PlayIcon, PlusIcon, RefreshIcon } from '@console/components/icons'
import { aggregationLabel } from '@console/components/dataset/fields/aggregations'
import { ComparisonValue } from '@console/components/dataset/editor/ComparisonValue'
import { comparisons, comparisonsFor, type Comparison } from '@console/components/dataset/fields/conditions'
import type { DatasetShape, DatasetSQLCapability, DocumentFormat } from '@console/types'
import ChartCard from '../../chart-spec/render/ChartCard'
import { SeriesControls } from '../dashboards/SeriesControls'
import { WeekStart } from '../dashboards/CalendarInputs'
import { AnalysisCalendar } from './AnalysisCalendar'
import { GRAINS } from '../../chart-spec/model/field'
import { copyText } from '../../clipboard'
import { useSpace } from '../../state/space'
import { analysisConditions, analysisFields, analysisLimit, analysisMetrics, analysisRequirements, analysisSource, buildAnalysis, changeAnalysisMetric, changeAnalysisWeekStart, defaultChoice, defaultOrder, removeAnalysisMetric, validLimit,
  type Analysis, type AnalysisChoice, type AnalysisCondition } from './analysis'
import { AnalysisDashboard } from './AnalysisDashboard'
import { MetricConditions } from './MetricConditions'
import './dataset-analysis.css'

type Destination = {
  onSql: (sql: string) => void
  onDashboard: (path: string) => void
  choice: AnalysisChoice
  onChange: (choice: AnalysisChoice) => void
  insert?: never
} | {
  onSql?: never
  onDashboard?: never
  choice?: never
  onChange?: never
  insert: { format: DocumentFormat; apply: (value: string) => void }
}

export function DatasetAnalysis({ slug, home, ...destination }: Destination & { slug: string; home: string }) {
  const { t, errorText } = useI18n()
  const shape = useQuery({
    queryKey: ['dataset-shape', home, slug, 'metadata'],
    queryFn: () => api.datasetShape(slug, { group: home, expressions: true }),
    retry: false,
  })
  if (shape.isError) return <div role="alert">
    <p className="field-error">{errorText(shape.error)}</p>
    <Button size="sm" onClick={() => void shape.refetch()}>{t('common.retry')}</Button>
  </div>
  if (!shape.data) return <div className="panel-loading"><Spinner /></div>
  return <AnalysisEditor key={`${home}:${slug}`} shape={shape.data.dataset} functions={shape.data.sqlFunctions} {...destination} />
}

function AnalysisEditor({ shape, functions, onSql, onDashboard, insert, choice: value, onChange }: Destination & { shape: DatasetShape; functions?: DatasetSQLCapability[] }) {
  const { t, locale } = useI18n()
  const space = useSpace()
  const fields = useMemo(() => analysisFields(shape, functions, { locale, t }), [shape, functions, locale, t])
  const [local, setLocal] = useState(defaultChoice)
  const choice = value ?? local
  const [preview, setPreview] = useState<{ sql: string; revision: number }>()
  const [running, setRunning] = useState(false)
  const [edited, setEdited] = useState(false)
  const update = onChange ?? setLocal
  const setChoice = (next: AnalysisChoice) => {
    // Returning to an earlier selection must not silently start another query.
    if (preview) setEdited(true)
    setPreview(undefined)
    setRunning(false)
    update(next)
  }
  const [dialog, setDialog] = useState<'document' | 'dashboard'>()
  const analysis = buildAnalysis(shape, fields, choice, locale)
  const measures = analysisMetrics(choice)
  const slots = measures.map((item) => {
    const field = fields.metrics.find((one) => one.value === item.metric)
    return { field, fn: item.fn || field?.functions[0] || '' }
  })
  const available = (item: typeof fields.metrics[number], index: number) => {
    const variants = item.functions.length ? item.functions : ['']
    return variants.filter((fn) => !slots.some((one, at) => at !== index && one.field === item && one.fn === fn))
  }
  const updateMetric = (index: number, metric: string, fn: string) => {
    press('analysis.measure')
    setChoice(changeAnalysisMetric(choice, index, { metric, fn }))
  }
  const incomplete = measures.some((item) => !item.metric)
  const canAdd = !incomplete && fields.metrics.some((item) => available(item, -1).length)
  const sql = analysis?.chart.sql
  const showing = preview && preview.sql === sql
  const group = fields.dimensions.find((one) => one.value === choice.dimension)
  const order = choice.order ?? defaultOrder(Boolean(group?.temporal))
  const invalidLimit = group && !validLimit(choice.limit)
  const { valid, missing } = analysisConditions(shape, fields, choice)
  const required = analysisRequirements(shape, choice)
  const filters = choice.filters ?? []
  const addFilter = (name: string) => {
    press('analysis.condition')
    setChoice({ ...choice, filters: [...new Set([...filters, name])] })
  }
  const conditions = choice.conditions ?? []
  const changeConditions = (next: AnalysisCondition[]) => setChoice({ ...choice, conditions: next })
  const add = (field: string) => {
    press('analysis.condition')
    changeConditions([...conditions, { field, op: 'eq', value: '' }])
  }
  return <section className="wb-dataset-analysis" aria-label={t('datasets.analyze')}>
    <div className="wb-analysis-controls">
      {fields.dimensions.length || choice.dimension ? <Field label={t('datasets.analysisDimension')}>
        <Combobox options={[{ value: '', label: t('datasets.analysisAll') }, ...fields.dimensions]}
          value={choice.dimension} onChange={(dimension) => {
            if (dimension !== choice.dimension) press('analysis.dimension')
            setChoice({ ...choice, dimension, grain: '', order: undefined, weekStart: undefined })
          }} />
      </Field> : null}
      {group?.grains.length ? <Field label={t('dashboards.grain')}>
        <Select value={choice.grain} onChange={(event) => setChoice({ ...choice, grain: event.target.value, weekStart: undefined })}>
          {['', ...group.grains].map((unit) => <option key={unit} value={unit}>{t(GRAINS[unit as keyof typeof GRAINS])}</option>)}
        </Select>
      </Field> : null}
      {group?.weekStart && choice.grain === 'week' ? <Field label={t('dashboards.weekStart')}>
        <WeekStart value={choice.weekStart} onChange={(day) => setChoice(changeAnalysisWeekStart(choice, day))} />
      </Field> : null}
      {group ? <>
        <Field label={t('dashboards.order')}>
          <Select value={order.by === 'dimension' ? 'dimension' : String(order.metricIndex ?? 0)}
            onChange={({ target }) => setChoice({ ...choice, order: target.value === 'dimension'
              ? { by: 'dimension', desc: order.desc }
              : { by: 'metric', metricIndex: Number(target.value), desc: order.desc } })}>
            <option value="dimension">{group.label}</option>
            {slots.map(({ field, fn }, index) => field ? <option key={index} value={index}>
              {fn ? `${aggregationLabel(fn, t)} · ${field.label}` : field.label}
            </option> : null)}
          </Select>
        </Field>
        <div className="wb-analysis-order">
          <Field label={t('dashboards.orderDirection')}>
            <Select value={order.desc ? 'desc' : 'asc'}
              onChange={(event) => setChoice({ ...choice, order: { ...order, desc: event.target.value === 'desc' } })}>
              <option value="desc">{t(group.temporal && order.by === 'dimension' ? 'datasets.analysisLatest' : 'dashboards.orderDesc')}</option>
              <option value="asc">{t(group.temporal && order.by === 'dimension' ? 'datasets.analysisFirst' : 'dashboards.orderAsc')}</option>
            </Select>
          </Field>
          <Field label={t('datasets.analysisLimit')} error={invalidLimit ? t('datasets.analysisLimitRange', { max: analysisLimit }) : undefined}>
            <Input type="number" value={choice.limit || ''} min={1} max={analysisLimit} step={1} inputMode="numeric"
              onChange={(event) => setChoice({ ...choice, limit: Number(event.target.value) })} />
          </Field>
        </div>
      </> : null}
    </div>
    {slots.map(({ field, fn }, index) => {
      const label = index === 0 ? t('datasets.analysisMetric') : t('datasets.analysisMetricN', { n: index + 1 })
      return <div key={index} className="wb-analysis-measure">
        <Field label={label}>
          <Combobox value={measures[index].metric} placeholder={t('datasets.analysisPickMeasure')}
            options={fields.metrics.map((one) => ({ ...one, disabled: !available(one, index).length }))}
            onChange={(metric) => {
              const selected = fields.metrics.find((one) => one.value === metric)
              if (selected && selected !== field) updateMetric(index, metric, available(selected, index)[0])
            }} />
        </Field>
        {field?.functions.length ? <Field label={t('dashboards.aggregate')}>
          <Select value={fn} onChange={(event) => updateMetric(index, field.value, event.target.value)}>
            {available(field, index).map((item) => <option key={item} value={item}>{aggregationLabel(item, t)}</option>)}
          </Select>
        </Field> : null}
        {group && field ? <div className="wb-analysis-series">
          <SeriesControls name={label} type={measures[index].type ?? (group.temporal ? 'line' : 'bar')}
            axis={slots.length > 1 ? measures[index].axis ?? 'left' : undefined}
            onType={(type) => update(changeAnalysisMetric(choice, index, { type }))}
            onAxis={(axis) => update(changeAnalysisMetric(choice, index, { axis }))} />
        </div> : null}
        <div className="wb-analysis-measure-actions" data-multiple={slots.length > 1 || undefined}>
          {slots.length > 1 ? <IconButton label={t('datasets.analysisRemoveMeasure', { name: label })}
            onClick={() => setChoice(removeAnalysisMetric(choice, index))}><CloseIcon size={15} /></IconButton> : null}
          {index === slots.length - 1 && canAdd ? <IconButton label={t('datasets.addMeasure')}
            onClick={() => setChoice({ ...choice, additional: [...(choice.additional ?? []), { metric: '', fn: '' }] })}>
            <PlusIcon size={16} />
          </IconButton> : null}
        </div>
      </div>
    })}
    <MetricConditions required={required} definitions={shape.dataDefinitions ?? []}
      defaultLocale={shape.defaultLocale} add={(item) => addFilter(item.name)} />
    {fields.calendars.length || choice.periods?.length || fields.filters.length || filters.length ? <div className="wb-analysis-filters">
      <AnalysisCalendar calendars={fields.calendars} choice={choice} onChange={setChoice} />
      {filters.map((name) => {
        const field = fields.filters.find((one) => one.value === name)
        return <span key={name} className="wb-analysis-saved-condition">
          <FunnelIcon size={13} /><span>{field?.label ?? name}</span>
          <IconButton label={t('dashboards.removeConditionValue', { value: field?.label ?? name })}
            onClick={() => setChoice({ ...choice, filters: filters.filter((entry) => entry !== name) })}>
            <CloseIcon size={13} />
          </IconButton>
        </span>
      })}
      {fields.filters.some((one) => !filters.includes(one.value)) ? <Combobox value=""
        options={fields.filters.filter((one) => !filters.includes(one.value))} aria-label={t('datasets.analysisFilter')}
        placeholder={t('datasets.savedConditionPicker')} onChange={addFilter} /> : null}
    </div> : null}
    {conditions.map((item, index) => {
      const field = fields.filterable.find((one) => one.value === item.field)
      const update = (next: Partial<AnalysisCondition>) => changeConditions(conditions.map((one, i) => i === index ? { ...one, ...next } : one))
      return <div key={index} className="wb-analysis-condition">
        <Field label={t('dashboards.filterColumn')} error={field ? undefined : t('datasets.analysisInvalid')}>
          <Combobox options={fields.filterable} value={item.field} onChange={(field) => update({ field, value: '', op: 'eq' })} />
        </Field>
        {field ? <>
          <Field label={t('dashboards.filterOp')}>
            <Select value={item.op} onChange={(event) => update({ op: event.target.value as Comparison })}>
              {comparisonsFor(field.type).map((op) => <option key={op} value={op}>{t(comparisons[op].label)}</option>)}
            </Select>
          </Field>
          <ComparisonValue type={field.type} value={item.value} onChange={(value) => update({ value })} />
        </> : null}
        <IconButton label={t('dashboards.removeCondition')} onClick={() => changeConditions(conditions.filter((_, i) => i !== index))}>
          <CloseIcon size={15} />
        </IconButton>
      </div>
    })}
    {conditions.length ? <span className="field-hint">{t('datasets.analysisConditionScope')}</span> : null}
    {missing.length ? <div className="wb-analysis-actions" role="status">
      <span className="field-hint">{t(shape.shardFanout ? 'datasets.shardKeysFanout' : 'datasets.shardKeysRequired', { keys: missing.join(', ') })}</span>
      {filters.length ? <span className="field-hint">{t('datasets.analysisShardDefinition')}</span> : null}
      {fields.filterable.filter((one) => missing.includes(one.path) && !conditions.some((item) => item.field === one.value && item.op === 'eq'))
        .map((one) => <Button key={one.value} size="sm" onClick={() => add(one.value)}>
          {t('datasets.analysisFixShard', { name: one.label })}
        </Button>)}
    </div> : null}
    <div className="wb-analysis-actions wb-analysis-tools" role="group" aria-label={t('datasets.analyze')}>
      <Button type="button" size="sm" variant="primary" icon={showing ? <RefreshIcon /> : <PlayIcon />}
        iconLabel={t(showing ? 'dashboards.refreshPreview' : 'datasets.analysisPreview')}
        loading={Boolean(showing && running)} disabled={!analysis}
        onClick={() => {
          if (!sql) return
          press('analysis.preview')
          setPreview({ sql, revision: (preview?.revision ?? 0) + 1 })
        }} />
      {fields.filterable.length ? <Button type="button" size="sm" variant="ghost" icon={<FunnelIcon />}
        iconLabel={t('datasets.analysisAddCondition')}
        onClick={() => add(fields.filterable.find((one) => missing.includes(one.path))?.value ?? fields.filterable[0].value)} /> : null}
      {onSql ? <>
        <Button type="button" size="sm" className="wb-analysis-destination" variant="ghost"
          aria-label={t('datasets.analysisSql')} title={t('datasets.analysisSql')} disabled={!analysis}
          onClick={() => { if (sql) { press('analysis.sql'); onSql(sql) } }}>
          SQL <ArrowUpRightIcon size={14} />
        </Button>
        {space.canEdit ? <Button type="button" size="sm" className="wb-analysis-dashboard" variant="ghost" icon={<DashboardIcon />}
          iconLabel={t('datasets.analysisDashboard')} aria-haspopup="dialog" disabled={!analysis} onClick={() => setDialog('dashboard')} /> : null}
        <Button type="button" size="sm" variant="ghost" icon={<NotePenIcon />} iconLabel={t('datasets.analysisDocument')}
          aria-haspopup="dialog" disabled={!analysis} onClick={() => { press('analysis.document'); setDialog('document') }} />
      </> : <Button type="button" size="sm" className="wb-analysis-destination" variant="secondary" icon={<NotePenIcon size={14} />} disabled={!analysis}
        onClick={() => {
          if (!analysis) return
          press('analysis.insert')
          insert.apply(analysisSource(analysis, insert.format, t))
        }}>
        {t(insert.format === 'markdown' ? 'datasets.analysisInsertChart' : 'datasets.analysisInsertTable')}
      </Button>}
    </div>
    {invalidLimit || required.length ? null : incomplete ? <p className="wb-analysis-hint" role="status">{t('datasets.analysisPickMeasure')}</p>
      : !valid ? <p className="wb-analysis-hint" role="status">{t('datasets.analysisFillConditions')}</p>
      : !analysis ? <div role="alert"><p className="field-error">{t('datasets.analysisInvalid')}</p>
        <Button size="sm" onClick={() => setChoice(defaultChoice)}>{t('datasets.analysisReset')}</Button></div>
      : showing ? <ChartCard panel={insert ? { ...analysis.chart, viz: analysis.panel.viz } : analysis.panel}
        fixedFilters={insert ? undefined : analysis.panel.filters} refreshKey={preview.revision} inspectable
        onChrome={(chrome) => setRunning(Boolean(chrome?.refreshing))} />
      : <p className="wb-analysis-hint" role="status">{t(edited || preview ? 'datasets.analysisEmpty' : 'datasets.analysisHint')}</p>}
    {sql ? <details className="wb-analysis-sql">
      <summary>Dataset SQL</summary>
      <pre>{sql}</pre>
    </details> : null}
    {analysis && dialog === 'document' ? <DocumentSource analysis={analysis} close={() => setDialog(undefined)} /> : null}
    {analysis && dialog === 'dashboard' && space.canEdit && onDashboard ? <AnalysisDashboard onOpen={(path) => {
      press('analysis.dashboard')
      onDashboard(path)
    }} analysis={analysis} datasetName={shape.name}
      close={() => setDialog(undefined)} /> : null}
  </section>
}

function DocumentSource({ analysis, close }: { analysis: Analysis; close: () => void }) {
  const { t } = useI18n()
  const [format, setFormat] = useState<DocumentFormat>('markdown')
  const [notice, setNotice] = useState<{ source: string; copied: boolean }>()
  const source = analysisSource(analysis, format, t)
  return <Modal open size="lg" title={t('datasets.analysisDocument')} onClose={close} footer={<>
    {notice?.source === source ? <span role="status" className={notice.copied ? 'field-hint' : 'field-error'}>
      {t(notice.copied ? 'shared.copied' : 'datasets.analysisCopyError')}</span> : null}
    <Button variant="ghost" onClick={close}>{t('common.close')}</Button>
    <Button variant="primary" icon={<CopyIcon />} onClick={async () => setNotice({ source, copied: await copyText(source) })}>
      {t('datasets.analysisCopy')}
    </Button>
  </>}>
    <Field label={t('datasets.analysisDocument')} hint={t(format === 'markdown' ? 'datasets.analysisMarkdown' : 'datasets.analysisHtml')}>
      <Select value={format} onChange={(event) => setFormat(event.target.value as DocumentFormat)}>
        <option value="markdown">{t('docs.formatMarkdown')}</option>
        <option value="html">{t('docs.formatHtml')}</option>
      </Select>
    </Field>
    <pre tabIndex={0} className="wb-analysis-source">{source}</pre>
  </Modal>
}
