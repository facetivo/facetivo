import { useId, useState } from 'react'
import { CheckIcon, ChevronDownIcon, SearchIcon } from '@console/components/icons'
import { InfoTip } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { catalogs, type MessageKey } from '@console/i18n/locales'
import type { ToolInfo } from '@console/types'
import { PanelSearch } from '../../pages/shell/Pane'
import './agent-tools.css'

export interface ToolGroup {
  provider: string
  label?: string
  items: (ToolInfo & { title?: string; interactiveOnly?: boolean })[]
}

interface AgentToolGroupsProps {
  groups: ToolGroup[]
  selected: ReadonlySet<string>
  readOnly: boolean
  onToolChange: (name: string) => void
  onGroupChange?: (names: string[], enabled: boolean) => void
  external?: boolean
}

function messageKey(prefix: string, value: string): MessageKey | undefined {
  const key = `${prefix}.${value}`
  return Object.hasOwn(catalogs.en.messages, key) ? key as MessageKey : undefined
}

export function AgentToolGroups({ groups, selected, readOnly, onToolChange, onGroupChange, external }: AgentToolGroupsProps) {
  const { t, locale } = useI18n()
  const [search, setSearch] = useState('')
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})
  const catalogId = useId()
  const titleOf = (name: string) => {
    const key = messageKey('agents.tool', name)
    return key ? t(key) : name.replaceAll('_', ' ')
  }
  const labelOf = (provider: string) => {
    const key = messageKey('agents.domain', provider)
    return key ? t(key) : provider.replaceAll('_', ' ')
  }
  const descriptionOf = (tool: ToolInfo) => {
    const key = messageKey('agents.toolHelp', tool.name)
    return key ? t(key) : tool.description
  }
  const available = new Set(groups.flatMap(({ items }) => items.map(({ name }) => name)))
  const unavailable = [...selected].filter((name) => !available.has(name))
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = (...values: string[]) => !term || values.some((value) => value.toLocaleLowerCase(locale).includes(term))
  const missing = unavailable.filter((name) => matches(name, titleOf(name), t('agents.toolUnavailable')))
  const visibleGroups = groups.map(({ provider, items, label = labelOf(provider) }) => ({
    provider,
    label,
    items: matches(label, provider) ? items : items.filter((tool) =>
      matches(tool.title ?? titleOf(tool.name), tool.name, descriptionOf(tool), tool.description)),
  })).filter(({ items }) => items.length > 0)

  return <div className="agent-tool-catalog">
    <div className="agent-tool-catalog-head">
      <PanelSearch value={search} onChange={(value) => { setSearch(value); setExpanded({}) }}
        placeholder={t(external ? 'externalTools.searchOperations' : 'agents.toolSearch')} icon={<SearchIcon size={15} />} />
      <p className="agent-tool-count">{t('agents.toolEnabledCount', { count: selected.size - unavailable.length })}</p>
    </div>
    {visibleGroups.map(({ provider, items, label }, index) => {
      const names = items.map(({ name }) => name)
      const count = names.filter((name) => selected.has(name)).length
      const all = count === names.length
      const open = expanded[provider] ?? (Boolean(term) || index === 0)
      const panelId = `${catalogId}-${index}`
      return <section key={provider} className="agent-tool-category">
        <div className="agent-tool-category-head">
          {!readOnly && onGroupChange ? <input type="checkbox" aria-label={t(term ? 'agents.toolGroupShown' : 'agents.toolGroupSelection', { name: label })}
            title={t(all ? 'agents.toolsClear' : 'agents.toolsSelectAll')}
            checked={all} ref={(input) => { if (input) input.indeterminate = count > 0 && !all }}
            onChange={(event) => onGroupChange(names, event.target.checked)} /> : null}
          <button type="button" className="agent-tool-category-toggle" aria-expanded={open} aria-controls={panelId}
            onClick={() => setExpanded((current) => ({ ...current, [provider]: !open }))}>
            <ChevronDownIcon size={14} aria-hidden="true" />
            <span>{label}</span>
            <small>{t(all ? 'agents.toolsCount' : 'agents.toolsEnabledOf', { count: all ? names.length : count, total: names.length })}</small>
          </button>
        </div>
        <ul id={panelId} className="agent-tool-catalog-rows" aria-label={label} hidden={!open}>
          {items.map((tool) => {
            const title = tool.title ?? titleOf(tool.name)
            const allowed = selected.has(tool.name)
            return <li key={tool.name}>
              {readOnly ? <span className="agent-tool-catalog-readout">
                <span className="agent-tool-catalog-mark" aria-hidden="true">{allowed ? <CheckIcon size={14} /> : null}</span>
                <span className="wb-visually-hidden">{t(allowed ? 'agents.toolEnabled' : 'agents.toolDisabled')} </span>
                <span>{title}</span>
              </span> : <label className="agent-tool-catalog-choice">
                <input type="checkbox" checked={allowed} onChange={() => onToolChange(tool.name)} />
                <span>{title}</span>
              </label>}
              {tool.interactiveOnly ? <span className="agent-tool-interactive">{t('externalTools.interactiveOnly')}</span> : null}
              <InfoTip label={title}>{external ? descriptionOf(tool) || title : `${descriptionOf(tool)}\n\n${tool.name}`}</InfoTip>
            </li>
          })}
        </ul>
      </section>
    })}
    {missing.length ? <section className="agent-tool-category">
      <h3>{t('agents.toolUnavailable')}</h3>
      <ul className="agent-tool-catalog-rows" aria-label={t('agents.toolUnavailable')}>
        {missing.map((name) => <li key={name}>
          {readOnly ? <span className="agent-tool-catalog-readout">{titleOf(name)}</span> : <label className="agent-tool-catalog-choice">
            <input type="checkbox" checked onChange={() => onToolChange(name)} /><span title={name}>{titleOf(name)}</span>
          </label>}
        </li>)}
      </ul>
    </section> : null}
    {!visibleGroups.length && !missing.length ? <p className="agent-tool-empty" role="status">
      {t(term ? 'common.nothingMatches' : 'agents.toolNoneAvailable')}
    </p> : null}
  </div>
}
