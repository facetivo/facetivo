import type { DatasetDefinitionMetadata } from '@console/types'
import { fieldDisplayName } from '@console/components/dataset/fields/fieldMetadata'
import { useI18n } from '@console/i18n'
import { PlusIcon } from '@console/components/icons'
import { Button } from '@console/components/ui'
import type { metricRequirements } from './metricRequirements'
import './metric-conditions.css'

export function MetricConditions({ required, definitions, defaultLocale, add }: {
  required: ReturnType<typeof metricRequirements>
  definitions: DatasetDefinitionMetadata[]
  defaultLocale: string
  add: (item: DatasetDefinitionMetadata) => void
}) {
  const { t, locale } = useI18n()
  const nameOf = (item: DatasetDefinitionMetadata) => fieldDisplayName(item, defaultLocale, locale)
  if (!required.length) return null
  return <section className="wb-required-conditions" aria-label={t('datasets.requiredConditions')} role="status">
    {required.map(({ metric, mode, missing }) => <div key={metric.name}>
      <span>{t(missing.length === 1 ? 'datasets.resolveOne' : mode === 'any' ? 'datasets.resolveAny' : 'datasets.resolveAll',
        { metric: nameOf(metric) })}</span>
      {missing.map((name) => {
        const item = definitions.find((one) => one.name === name && one.kind === 'filter')
        return item ? <Button type="button" key={name} size="sm" variant="ghost" icon={<PlusIcon size={14} />}
          title={item.description || item.expression} aria-label={t('datasets.applyRule', { name: nameOf(item) })}
          onClick={() => add(item)}>{nameOf(item)}</Button>
          : <span key={name} className="field-error">{t('datasets.ruleUnknown', { name })}</span>
      })}
    </div>)}
    <span className="field-hint">{t('datasets.requirementScope')}</span>
  </section>
}
