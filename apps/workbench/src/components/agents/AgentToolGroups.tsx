import { useId, useRef, useState } from 'react'
import { CheckIcon, ChevronDownIcon, CloseIcon, SearchIcon } from '@console/components/icons'
import { Button, Drawer, IconButton, InfoTip } from '@console/components/ui'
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
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [closed, setClosed] = useState<Record<string, boolean>>({})
  const searchRef = useRef<HTMLInputElement>(null)
  const manageRef = useRef<HTMLButtonElement>(null)
  const catalogId = useId()
  const available = groups.flatMap(({ items }) => items)
  const titles = new Map(available.map(({ name, title }) => [name, title]))
  const titleOf = (name: string) => {
    const title = titles.get(name)
    if (title) return title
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
  const availableNames = new Set(available.map(({ name }) => name))
  const unavailable = [...selected].filter((name) => !availableNames.has(name))
  const selection = groups.map(({ provider, label = labelOf(provider), items }) => ({
    provider, label, names: items.map(({ name }) => name).filter((name) => selected.has(name)),
  })).filter(({ names }) => names.length > 0)
  if (unavailable.length) selection.push({ provider: '', label: t('agents.toolUnavailable'), names: unavailable })
  const selectedCount = selection.reduce((count, { names }) => count + names.length, 0)
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = (values: string[]) => values.some((value) => value.toLocaleLowerCase(locale).includes(term))
  const visibleGroups = groups.map(({ provider, items, label = labelOf(provider) }) => ({
    provider,
    label,
    items: !term || matches([label, provider]) ? items : items.filter((tool) =>
      matches([titleOf(tool.name), tool.name, descriptionOf(tool), tool.description])),
  })).filter(({ items }) => items.length > 0)
  const missingMatches = unavailable.filter((name) => !term || matches([name, titleOf(name), t('agents.toolUnavailable')]))
  const manage = () => {
    setSearch('')
    setClosed({})
    setOpen(true)
  }
  const updateSearch = (value: string) => {
    setSearch(value)
    setClosed({})
  }
  const manageLabel = t(external ? 'externalTools.agentManage' : readOnly ? 'agents.toolView' : 'agents.toolManage')

  return <>
    <div className="agent-tool-overview">
      <div className="agent-tool-overview-head">
        {selectedCount ? <p className="agent-tool-overview-count">{t('agents.toolEnabledCount', { count: selectedCount })}</p>
          : <p className="agent-tool-empty" role="status">{t(external ? 'externalTools.agentSelectedNone' : 'agents.toolNoneSelected')}</p>}
        <Button ref={manageRef} type="button" size="sm" onClick={manage}>{manageLabel}</Button>
      </div>
      {selection.length ? <ul className="agent-tool-preview" role="list" aria-label={t('agents.toolSelectedList')}>
        {selection.map(({ provider, label, names }, index) => <li key={provider}>
          <details open={index === 0 || undefined}>
            <summary>
              <ChevronDownIcon size={14} aria-hidden="true" />
              <span>{label}</span>
              <small>{t('agents.toolsCount', { count: names.length })}</small>
            </summary>
            <ul className="agent-tool-selection-items" role="list" aria-label={label}>
              {names.map((name) => <li key={name} className="agent-tool-selection-item">
                {provider ? <CheckIcon size={13} aria-hidden="true" /> : null}
                <span>{titleOf(name)}</span>
                {!readOnly ? <IconButton type="button" label={t('agents.toolRemove', { name: titleOf(name) })} onClick={() => {
                  onToolChange(name)
                  manageRef.current?.focus()
                }}><CloseIcon size={12} /></IconButton> : null}
              </li>)}
            </ul>
          </details>
        </li>)}
      </ul> : null}
    </div>
    {open ? <Drawer open title={manageLabel} className="agent-tool-picker-drawer"
      initialFocusRef={searchRef} onClose={() => setOpen(false)} footer={<Button variant="primary" onClick={() => setOpen(false)}>{t('agents.toolDone')}</Button>}>
      <div className="agent-tool-catalog">
        <PanelSearch value={search} onChange={updateSearch} placeholder={t('agents.toolSearch')} inputRef={searchRef} icon={<SearchIcon size={15} />} />
        <div className="agent-tool-catalog-groups">
          {visibleGroups.map(({ provider, items, label }) => {
            const names = items.map(({ name }) => name)
            const all = names.every((name) => selected.has(name))
            const partial = !all && names.some((name) => selected.has(name))
            const panelId = `${catalogId}-${provider}`
            return <section key={provider} className="agent-tool-category">
              <div className="agent-tool-category-head">
                {!readOnly && onGroupChange ? <input type="checkbox" aria-label={t(term ? 'agents.toolGroupShown' : 'agents.toolGroupSelection', { name: label })}
                  title={t(all ? 'agents.toolsClear' : 'agents.toolsSelectAll')}
                  checked={all} ref={(input) => { if (input) input.indeterminate = partial }}
                  onChange={(event) => onGroupChange(names, event.target.checked)} /> : null}
                <button type="button" className="agent-tool-category-toggle" aria-expanded={!closed[provider]} aria-controls={panelId}
                  onClick={() => setClosed((previous) => ({ ...previous, [provider]: !previous[provider] }))}>
                  {label}<ChevronDownIcon size={14} aria-hidden="true" />
                </button>
              </div>
              <ul id={panelId} className="agent-tool-catalog-rows" hidden={closed[provider]}>
                {items.map((tool) => {
                  const title = titleOf(tool.name)
                  const allowed = selected.has(tool.name)
                  return <li key={tool.name}>
                    {readOnly ? <span className="agent-tool-catalog-readout" data-enabled={allowed || undefined}>
                      <span className="agent-tool-catalog-mark" aria-hidden="true">{allowed ? <CheckIcon size={14} /> : null}</span>
                      <span className="wb-visually-hidden">{t(allowed ? 'agents.toolEnabled' : 'agents.toolDisabled')} </span>
                      <span title={title}>{title}</span>
                    </span> : <label className="agent-tool-catalog-choice">
                      <input type="checkbox" checked={allowed} onChange={() => onToolChange(tool.name)} />
                      <span title={title}>{title}</span>
                    </label>}
                    {tool.interactiveOnly && <span className="agent-tool-interactive" title={t('externalTools.interactiveOnly')}>
                      {t('externalTools.interactiveOnly')}
                    </span>}
                    <InfoTip label={title}>{external ? descriptionOf(tool) || title : `${descriptionOf(tool)}\n\n${tool.name}`}</InfoTip>
                  </li>
                })}
              </ul>
            </section>
          })}
          {missingMatches.length ? <section className="agent-tool-category">
            <h3>{t('agents.toolUnavailable')}</h3>
            <ul className="agent-tool-catalog-rows">
              {missingMatches.map((name) => <li key={name}>
                {readOnly ? <span className="agent-tool-catalog-readout">{titleOf(name)}</span> : <label className="agent-tool-catalog-choice">
                  <input type="checkbox" checked onChange={() => onToolChange(name)} /><span title={name}>{titleOf(name)}</span>
                </label>}
              </li>)}
            </ul>
          </section> : null}
          {!visibleGroups.length && !missingMatches.length ? <p className="agent-tool-empty" role="status">{t('common.nothingMatches')}</p> : null}
        </div>
      </div>
    </Drawer> : null}
  </>
}
