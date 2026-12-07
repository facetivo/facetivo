import { useId, useRef, useState } from 'react'
import { InfoIcon, SearchIcon } from '@console/components/icons'
import { Field, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { MCPWorkspace, MCPWorkspaceSelection } from '@console/lib/api'
import { mcpToolLabel } from './mcpToolLabel'
import './mcp-access.css'

const toolGroups = [
  { label: 'mcp.toolGroup.general', prefixes: [] },
  { label: 'mcp.toolGroup.data', prefixes: ['dataset', 'prometheus'] },
  { label: 'mcp.toolGroup.dashboards', prefixes: ['dashboard'] },
  { label: 'mcp.toolGroup.documents', prefixes: ['brief', 'document', 'object'] },
  { label: 'mcp.toolGroup.conversation', prefixes: ['ask', 'channel', 'memory', 'note', 'preset'] },
  { label: 'mcp.toolGroup.external', prefixes: ['external'] },
] as const

function toolGroup(name: string) {
  const [prefix] = name.split('_', 1)
  return toolGroups.find(({ prefixes }) => prefixes.some((entry) => entry === prefix))?.label ?? toolGroups[0].label
}

export function mcpGrantedWorkspaces(workspaces: MCPWorkspace[], selection: MCPWorkspaceSelection[]): MCPWorkspace[] {
  const byWorkspace = new Map(selection.map(({ id, tools }) => [id, new Set(tools)]))
  return workspaces.flatMap((workspace) => {
    const selected = byWorkspace.get(workspace.id)
    const tools = workspace.tools.filter(({ name }) => selected?.has(name))
    return tools.length > 0 ? [{ ...workspace, tools }] : []
  })
}

export function MCPWorkspacePicker({ workspaces, selection, onChange, disabled }: {
  workspaces: MCPWorkspace[]
  selection: MCPWorkspaceSelection[]
  onChange: (selection: MCPWorkspaceSelection[]) => void
  disabled: boolean
}) {
  const { t } = useI18n()
  const pickerId = useId()
  const layoutRef = useRef<HTMLDivElement>(null)
  const byWorkspace = new Map(selection.map(({ id, tools }) => [id, new Set(tools)]))
  const choices = workspaces.map((workspace) => {
    const selected = byWorkspace.get(workspace.id)
    const names = new Set(workspace.tools.map(({ name }) => name).filter((name) => selected?.has(name)))
    return { workspace, names, label: workspace.id === 'personal' ? t('spaces.personal') : workspace.name }
  })
  const [workspaceId, setWorkspaceId] = useState(() => (
    choices.find(({ names }) => names.size > 0) ?? choices.find(({ workspace }) => workspace.tools.length > 0) ?? choices[0]
  )?.workspace.id)
  const active = choices.find(({ workspace }) => workspace.id === workspaceId) ?? choices[0]

  if (!active) return <p className="field-hint">{t('mcp.noWorkspaces')}</p>

  const switchWorkspace = (id: string, control: HTMLElement) => {
    setWorkspaceId(id)
    const layout = layoutRef.current
    const navigator = control.closest('.mcp-workspace-rail, .mcp-workspace-switcher')
    if (layout && navigator && navigator.getBoundingClientRect().top > layout.getBoundingClientRect().top + 1) {
      layout.scrollIntoView({ block: 'start' })
    }
  }

  const changeWorkspace = (names: Set<string>) => {
    const remaining = selection.filter(({ id }) => id !== active.workspace.id)
    onChange(names.size > 0 ? [...remaining, { id: active.workspace.id, tools: [...names] }] : remaining)
  }

  return <div className="mcp-workspaces">
    <div ref={layoutRef} className="mcp-workspace-layout" data-multiple={choices.length > 1 || undefined}>
      {choices.length > 1 && <>
        <nav className="mcp-workspace-rail" aria-labelledby={`${pickerId}-workspaces`}>
          <h2 className="field-label" id={`${pickerId}-workspaces`}>{t('mcp.workspaces')}</h2>
          <ul>
            {choices.map(({ workspace, label, names }, index) => {
              const nameId = `${pickerId}-name-${index}`
              const countId = `${pickerId}-count-${index}`
              return <li key={workspace.id}>
                <button type="button" aria-pressed={active.workspace.id === workspace.id} aria-labelledby={nameId}
                  aria-describedby={names.size > 0 ? countId : undefined} disabled={disabled}
                  onClick={(event) => switchWorkspace(workspace.id, event.currentTarget)}>
                  <span id={nameId}>{label}</span>
                  {names.size > 0 && <span id={countId} className="mcp-workspace-count">
                    {t('mcp.workspaceSelectionCount', { count: names.size })}
                  </span>}
                </button>
              </li>
            })}
          </ul>
        </nav>
        <div className="mcp-workspace-switcher">
          <Field label={t('mcp.workspaces')}>
            <Select value={active.workspace.id} disabled={disabled}
              onChange={(event) => switchWorkspace(event.currentTarget.value, event.currentTarget)}>
              {choices.map(({ workspace, label, names }) => (
                <option key={workspace.id} value={workspace.id}>
                  {names.size > 0 ? `${label} (${t('mcp.workspaceSelectionCount', { count: names.size })})` : label}
                </option>
              ))}
            </Select>
          </Field>
        </div>
      </>}
      <WorkspaceTools key={active.workspace.id} workspace={active.workspace} workspaceName={active.label}
        disabled={disabled} selected={active.names} onChange={changeWorkspace} />
    </div>
  </div>
}

function WorkspaceTools({ workspace, workspaceName, disabled, selected, onChange }: {
  workspace: MCPWorkspace
  workspaceName: string
  disabled: boolean
  selected: ReadonlySet<string>
  onChange: (names: Set<string>) => void
}) {
  const { t } = useI18n()
  const panelId = useId()
  const [search, setSearch] = useState('')
  const query = search.trim().toLocaleLowerCase()
  const matching = workspace.tools.map((tool) => ({
    tool,
    label: mcpToolLabel(tool, t),
    group: toolGroup(tool.name),
  })).filter(({ tool, label }) => !query || [label.name, tool.name, tool.description]
    .some((text) => text.toLocaleLowerCase().includes(query)))
  const checkedCount = matching.filter(({ tool }) => selected.has(tool.name)).length
  const allSelected = matching.length > 0 && checkedCount === matching.length

  const choose = (names: string[], checked: boolean) => {
    const next = new Set(selected)
    for (const name of names) {
      if (checked) next.add(name)
      else next.delete(name)
    }
    onChange(next)
  }

  return <fieldset className="mcp-permissions" aria-label={workspaceName} disabled={disabled}>
    <div className="mcp-permissions-head">
      <h2 className="mcp-current-workspace">{workspaceName}</h2>
      <p className="mcp-tool-count" aria-live="polite">
        {t('mcp.workspaceToolCount', { selected: selected.size, total: workspace.tools.length })}
      </p>
    </div>
    {workspace.tools.length > 0 ? <>
      <div className="mcp-permissions-toolbar">
        <label className="mcp-tool-search">
          <SearchIcon size={16} aria-hidden="true" />
          <Input type="search" aria-label={t('mcp.searchTools')} placeholder={t('mcp.searchTools')}
            value={search} onChange={(event) => setSearch(event.currentTarget.value)} />
        </label>
        {matching.length > 0 && <label className="mcp-select-all">
          <input type="checkbox" checked={allSelected}
            aria-label={query ? t('mcp.selectSearchResults') : t('mcp.selectWorkspaceTools', { name: workspaceName })}
            ref={(input) => { if (input) input.indeterminate = checkedCount > 0 && !allSelected }}
            onChange={(event) => choose(matching.map(({ tool }) => tool.name), event.currentTarget.checked)} />
          {t(query ? 'mcp.selectSearchResults' : 'shared.selectAll')}
        </label>}
      </div>
      {matching.length === 0 ? <p className="field-hint mcp-tool-empty">{t('mcp.noMatchingTools')}</p>
        : <div className="mcp-tool-groups">
          {toolGroups.map(({ label: group }) => {
            const entries = matching.filter((entry) => entry.group === group)
            if (entries.length === 0) return null
            const heading = `${panelId}-${group}`
            return <section className="mcp-tool-group" key={group} aria-labelledby={heading}>
              <h3 id={heading}>{t(group)}</h3>
              <ul>
                {entries.map(({ tool, label }, index) => {
                  const detailsId = `${heading}-${index}`
                  const hasDetails = Boolean(label.external || label.description)
                  const note = tool.requiresConversation ? t('mcp.requiresConversation') : label.external ? t('mcp.externalTool') : ''
                  return <li className="mcp-tool" key={tool.name} data-details={hasDetails || undefined}>
                    <label className="mcp-tool-choice" title={tool.name}>
                      <input type="checkbox" aria-labelledby={`${detailsId}-name`}
                        aria-describedby={note ? `${detailsId}-note` : undefined} checked={selected.has(tool.name)}
                        onChange={(event) => choose([tool.name], event.currentTarget.checked)} />
                      <span className="mcp-tool-label">
                        <span id={`${detailsId}-name`}>{label.name}</span>
                        {note && <span className={tool.requiresConversation ? 'mcp-tool-note' : 'wb-visually-hidden'}
                          id={`${detailsId}-note`}>{note}</span>}
                      </span>
                    </label>
                    {hasDetails && <details className="mcp-tool-info">
                      <summary aria-label={t('mcp.toolDetailsFor', { name: label.name })} title={t('mcp.toolDetailsFor', { name: label.name })}>
                        <InfoIcon size={16} aria-hidden="true" />
                      </summary>
                      <div className="mcp-tool-info-content">
                        <code>{tool.name}</code>
                        {label.description && <p>{label.description}</p>}
                      </div>
                    </details>}
                  </li>
                })}
              </ul>
            </section>
          })}
        </div>}
    </> : <p className="field-hint mcp-tool-empty">{t('mcp.noTools')}</p>}
  </fieldset>
}
