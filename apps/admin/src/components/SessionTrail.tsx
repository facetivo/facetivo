import { useQuery } from '@tanstack/react-query'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'

/** One step of a visit: where the person was, and what they did there. */
interface Step {
  at: string
  entity: string
  entityId: string
  action: string
}

function clock(at: string, locale: string): string {
  return new Date(at).toLocaleTimeString(locale, { hour12: false })
}

/**
 * One visit, as the steps it went through: the page first, then what happened on it.
 *
 * The heartbeat is not a step — it says nothing a person did — so it is left out; opening, leaving
 * and pressing something are the three that answer "what did they do here".
 */
export function SessionTrail({ sessionId }: { sessionId: string }) {
  const { t, locale } = useI18n()
  const sequence = useQuery({
    queryKey: ['sessionSequence', sessionId],
    queryFn: () => api.sessionSequence(sessionId),
    enabled: Boolean(sessionId),
  })

  if (sequence.isPending) {
    return (
      <div className="panel-loading">
        <Spinner />
      </div>
    )
  }

  const steps: Step[] = []
  for (const step of sequence.data?.items ?? []) {
    const open = { at: step.occurredAt, entity: step.entity, entityId: step.entityId }
    if (step.name === 'page.view') {
      steps.push({ ...open, action: t('insights.actionOpen') })
    } else if (step.name === 'page.leave') {
      steps.push({ ...open, action: t('insights.actionLeave') })
    } else if (step.name === 'ui.click') {
      const target = typeof step.props.target === 'string' ? step.props.target : ''
      if (target) steps.push({ ...open, action: target })
    }
  }

  if (steps.length === 0) return <p className="insight-empty">{t('insights.noTrail')}</p>

  return (
    <table className="data-table trail-table">
      <colgroup>
        <col style={{ width: '5.5rem' }} />
        <col style={{ width: '8rem' }} />
        <col />
        <col style={{ width: '15rem' }} />
      </colgroup>
      <thead>
        <tr>
          <th>{t('insights.at')}</th>
          <th>{t('insights.page')}</th>
          <th>{t('insights.pageId')}</th>
          <th>{t('insights.action')}</th>
        </tr>
      </thead>
      <tbody>
        {steps.map((step, index) => (
          <tr key={`${step.at}:${index}`}>
            <td className="mono">{clock(step.at, locale)}</td>
            <td className="trail-page">{step.entity}</td>
            <td className="mono trail-id">{step.entityId}</td>
            <td className="mono">{step.action}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
