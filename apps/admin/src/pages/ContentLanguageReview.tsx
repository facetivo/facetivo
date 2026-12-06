import { useId } from 'react'
import { ChevronRightIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { catalogs, type Locale, type MessageKey, type MessageParams } from '@console/i18n/locales'
import type { ContentLanguageReview as Review } from '@console/types'

type Gap = Review['gaps'][number]
type Translate = (key: MessageKey, params?: MessageParams) => string

const resourceHeadings: Record<Gap['kind'], MessageKey> = {
  agent: 'contentLanguage.resource.agent',
  dataset: 'nav.datasets',
  dashboard: 'contentLanguage.resource.dashboard',
  role: 'nav.roles',
}

const nestedLocations: Record<string, MessageKey> = {
  element: 'contentLanguage.location.arrayElement',
  key: 'contentLanguage.location.mapKey',
  value: 'contentLanguage.location.mapValue',
}

function fieldLabel({ kind, field }: Gap, t: Translate): string {
  if (field === 'duplicateName') return t('contentLanguage.duplicateName')
  if (kind === 'agent' || kind === 'role') {
    switch (field.split('.').at(-1)) {
      case 'name': return t('access.roleName')
      case 'description': return t('common.description')
      case 'starters': return t('agents.starters')
    }
  }
  if (kind === 'dataset') {
    const datasetField = /^(columns|measures)\[\d+\] \((.*?)\)(.*)\.(labels|description)$/s.exec(field)
    if (datasetField) {
      const [, group, root, nested, attribute] = datasetField
      const location = [t(group === 'columns' ? 'contentLanguage.location.column' : 'datasets.measureName'), root]
      for (const match of nested.matchAll(/\.fields\[\d+\] \((.*?)\)(?=\.|$)|\.(element|key|value)(?=\.|$)/gs)) {
        location.push(match[1] ?? t(nestedLocations[match[2]]))
      }
      return [...location, t(attribute === 'labels' ? 'datasets.displayName' : 'common.description')].join(' · ')
    }
  }
  if (kind === 'dashboard') {
    const panel = /^panels\[(\d+)\]\.(title|labels\.(.+))$/.exec(field)
    if (panel) {
      const attribute = panel[3] ? t('contentLanguage.location.outputLabel', { name: panel[3] }) : t('dashboards.panelTitle')
      return [t('contentLanguage.location.panel', { number: Number(panel[1]) + 1 }), attribute].join(' · ')
    }
    const filter = /^sections\[(\d+)\]\.filters\[(\d+)\]\.name$/.exec(field)
    if (filter) {
      return [
        t('contentLanguage.location.panelGroup', { number: Number(filter[1]) + 1 }),
        t('contentLanguage.location.filter', { number: Number(filter[2]) + 1 }),
      ].join(' · ')
    }
  }
  return field
}

export function ContentLanguageReview({ report, language }: { report: Review; language: Locale }) {
  const { t } = useI18n()
  const title = useId()
  const groups = new Map<Gap['kind'], Map<string, Gap[]>>()
  for (const gap of report.gaps) {
    let group = groups.get(gap.kind)
    if (!group) {
      group = new Map()
      groups.set(gap.kind, group)
    }
    const resource = group.get(gap.id)
    if (resource) resource.push(gap)
    else group.set(gap.id, [gap])
  }

  return <section className="content-language-review" aria-labelledby={title}>
    <header>
      <h3 id={title}>{t('contentLanguage.reviewTitle', { language: catalogs[language].name })}</h3>
      <p className="muted" role="status">{t('contentLanguage.reviewFailed', { count: report.total })}</p>
    </header>
    <div className="content-language-review-groups">
      {[...groups].map(([kind, resources]) => <section key={kind} className="content-language-review-group">
        <h4>{t(resourceHeadings[kind])}</h4>
        {[...resources].map(([id, gaps]) => {
          const { name, ownerName, spaceName } = gaps[0]
          const context = ownerName ? [spaceName || t('spaces.personal'), ownerName].join(' · ') : spaceName
          return <details className="content-language-review-resource" key={id}>
            <summary>
              <ChevronRightIcon size={14} />
              <span className="content-language-review-name" title={context ? `${name} · ${context}` : name}>
                <span>{name}</span>
                {context ? <span className="muted"> · {context}</span> : null}
              </span>
              <span className="content-language-review-count">
                {t(gaps.length === 1 ? 'contentLanguage.oneIssue' : 'contentLanguage.issueCount', { count: gaps.length })}
              </span>
            </summary>
            <ul>{gaps.map((gap) => <li key={gap.field}>{fieldLabel(gap, t)}</li>)}</ul>
          </details>
        })}
      </section>)}
    </div>
    {report.total > report.gaps.length ? <p className="muted">{t('contentLanguage.moreGaps', { count: report.gaps.length })}</p> : null}
  </section>
}
