import { useId, useState } from 'react'
import { Button, InfoTip, Modal } from '@console/components/ui'
import { ChevronRightIcon } from '@console/components/icons'
import { useI18n, type MessageKey } from '@console/i18n'
import type { ChartKind } from '../../../chart-spec/model/spec'
import { ChartKindPreview } from '../../../chart-spec/render/ChartKindPreview'

type DataChartKind = Exclude<ChartKind, 'text'>

export const chartTypeLabels = {
  bar: 'dashboards.chartBar', line: 'dashboards.chartLine', area: 'dashboards.chartArea', pie: 'dashboards.chartPie',
  table: 'dashboards.chartTable', number: 'dashboards.chartNumber', pivot: 'dashboards.chartPivot',
  heatmap: 'dashboards.chartHeatmap', sunburst: 'dashboards.chartSunburst', funnel: 'dashboards.chartFunnel',
  waterfall: 'dashboards.chartWaterfall', sankey: 'dashboards.chartSankey', scatter: 'dashboards.chartScatter',
  histogram: 'dashboards.chartHistogram', boxplot: 'dashboards.chartBoxplot', divergingBar: 'dashboards.chartDiverging',
  radar: 'dashboards.chartRadar', gauge: 'dashboards.chartGauge',
} satisfies Record<DataChartKind, MessageKey>

const allKinds = Object.keys(chartTypeLabels) as DataChartKind[]
const commonKinds = allKinds.slice(0, 6)

export function ChartTypes({ selected, fits, onSelect, kinds = allKinds }: {
  kinds?: DataChartKind[]; selected: ChartKind; fits: (kind: DataChartKind) => boolean; onSelect: (kind: DataChartKind) => void
}) {
  const { t } = useI18n()
  const id = useId()
  const [choice, setChoice] = useState<DataChartKind>()
  const title = t('dashboards.chartType')
  const common = commonKinds.filter((kind) => kinds.includes(kind))
  const quickKinds = kinds.length <= commonKinds.length ? kinds : selected === 'text' || common.includes(selected)
    ? common : [...common.slice(0, -1), selected]
  const gallery = (kinds: DataChartKind[], value: ChartKind, onChange: (kind: DataChartKind) => void, inDialog = false) => (
    <div className={`wb-explore-chart-gallery${inDialog ? ' wb-explore-chart-picker' : ''}`} role="radiogroup"
      aria-label={inDialog ? title : undefined} aria-labelledby={inDialog ? undefined : id}>
      {kinds.map((kind) => {
        const label = t(chartTypeLabels[kind])
        return <label key={kind} className="wb-explore-chart-choice" title={label}>
          <input type="radio" name={inDialog ? `${id}-picker` : id} value={kind} checked={value === kind}
            disabled={selected !== kind && !fits(kind)} onChange={() => onChange(kind)} />
          <span className="wb-explore-chart-choice-content">
            <ChartKindPreview kind={kind} />
            <span>{label}</span>
          </span>
        </label>
      })}
    </div>
  )

  return <section className="wb-explore-chart-types">
    <div className="wb-explore-chart-types-head">
      <h2 id={id}>{title}</h2>
      <InfoTip label={title}>{t('dashboards.chartTypeSamples')}</InfoTip>
    </div>
    {gallery(quickKinds, selected, onSelect)}
    {kinds.length > quickKinds.length ? <Button size="sm" variant="ghost" className="wb-explore-more-charts" aria-haspopup="dialog"
      onClick={() => setChoice(selected === 'text' ? 'bar' : selected)}>
      {t('dashboards.moreChartTypes')}<ChevronRightIcon size={14} />
    </Button> : null}
    {choice ? <Modal open size="lg" title={title} onClose={() => setChoice(undefined)}
      footer={<>
        <Button variant="ghost" onClick={() => setChoice(undefined)}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={choice !== selected && !fits(choice)} onClick={() => {
          onSelect(choice)
          setChoice(undefined)
        }}>{t('dashboards.apply')}</Button>
      </>}>
      {gallery(kinds, choice, setChoice, true)}
    </Modal> : null}
  </section>
}
