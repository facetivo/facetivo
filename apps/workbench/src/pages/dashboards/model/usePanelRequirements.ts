import { useQueries } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { fieldDisplayName } from '@console/components/dataset/fields/fieldMetadata'
import type { DashboardPanel, DashboardSection } from '@console/types'
import { useI18n } from '@console/i18n'
import { fieldLabelsOf, pickText, structuredChartTitle } from '../../../chart-spec/model/text'
import { metricRequirements } from '../../datasets/metricRequirements'
import { datasetOf, effectiveConditions } from './dashboard'

export function panelMetrics({ question }: DashboardPanel) {
  return [...(question?.select ?? []), ...(question?.order ?? [])]
    .flatMap(({ expr }) => expr?.kind === 'definition' && expr.name ? [expr.name] : [])
}

// Check the draft, including collapsed groups. Reuse each chart's dataset
// metadata, so moving a panel or undoing a move needs no new query.
export function usePanelRequirements(home: string, panels: DashboardPanel[], sections: DashboardSection[]) {
  const { t, locale } = useI18n()
  const affected = panels.flatMap((panel) => {
    const metrics = panelMetrics(panel)
    const slug = metrics.length && datasetOf(panel, sections)
    return slug ? [{ panel, metrics, slug }] : []
  })
  const slugs = [...new Set(affected.map(({ slug }) => slug))]
  const shapes = useQueries({
    queries: slugs.map((slug) => ({
      queryKey: ['dataset-shape', home, slug],
      queryFn: () => api.datasetShape(slug, { group: home }),
      staleTime: 0, refetchOnWindowFocus: true, retry: false,
    })),
  })
  return affected.flatMap(({ panel, metrics, slug }) => {
    const shape = shapes[slugs.indexOf(slug)].data?.dataset
    if (!shape?.dataDefinitions) return []
    const group = sections.find((one) => one.id === panel.section)
    const applied = effectiveConditions(group?.definitionFilters, panel.question?.definitionFilters)
    const needs = metricRequirements(shape.dataDefinitions, metrics, applied)
    if (!needs.length) return []
    const label = (name: string) => {
      const ref = shape.dataDefinitions?.find((one) => one.name === name)
      return ref ? fieldDisplayName(ref, shape.defaultLocale, locale) : '@' + name
    }
    const title = pickText(panel.title, locale, panel.defaultLocale) ||
      structuredChartTitle(panel, fieldLabelsOf(shape, panel.question, { semantic: true }), locale, shape.defaultLocale)
    const messages = needs.map(({ metric, missing, mode }) => t('datasets.chartRequirement', {
      metric: label(metric.name), conditions: missing.map(label).join(t(mode === 'any' ? 'datasets.conditionsOr' : 'datasets.conditionsAnd')),
    }))
    return [{ panel, title: title || t('dashboards.untitledPanel'), message: messages.join(' ') }]
  })
}
