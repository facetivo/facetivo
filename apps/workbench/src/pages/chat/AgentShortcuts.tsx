import { useId, useState } from 'react'
import { ChevronDownIcon, ChevronUpIcon } from '@console/components/icons'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import type { Agent } from '@console/types'
import AgentGlyph from '../../components/agents/AgentGlyph'

export function AgentShortcuts({ agents, onPick, more }: {
  agents: Agent[]
  onPick: (agent: Agent) => void
  more?: { loading: boolean; load: () => void; failed: boolean }
}) {
  const { t, locale } = useI18n()
  const [expanded, setExpanded] = useState(false)
  const list = useId()
  return <section className="wb-agent-shortcuts" aria-label={t('workbench.pickAgent')}>
    <div className="wb-home-section-head">
      <h2>{t('workbench.pickAgent')}</h2>
      {(agents.length > 3 || more) && <button type="button" aria-expanded={expanded} aria-controls={list}
        onClick={() => setExpanded(!expanded)}>
        {t(expanded ? 'workbench.fewerAgents' : 'workbench.moreAgents')}
        {expanded ? <ChevronUpIcon size={15} /> : <ChevronDownIcon size={15} />}
      </button>}
    </div>
    <div className="wb-agent-list" id={list}>
      {(expanded ? agents : agents.slice(0, 3)).map((agent) => {
        const name = localizedText(agent.name, agent.defaultLocale, locale)
        const description = localizedText(agent.description, agent.defaultLocale, locale)
        return <button key={agent.id} type="button" className="wb-agent-option" aria-label={name}
          aria-description={description || undefined} title={description ? `${name} · ${description}` : name} onClick={() => onPick(agent)}>
          <span className="wb-agent-symbol" data-icon={agent.icon}><AgentGlyph icon={agent.icon} size={19} /></span>
          <span className="wb-agent-copy"><strong>{name}</strong>{description && <span>{description}</span>}</span>
        </button>
      })}
    </div>
    {expanded && more && <Button size="sm" variant="ghost" loading={more.loading} onClick={more.load}>
      {t(more.failed ? 'workbench.loadRetry' : 'common.loadMore')}
    </Button>}
  </section>
}
