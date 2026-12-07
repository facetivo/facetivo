import { useId, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useLocation } from 'react-router-dom'
import { Button, Field, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { type MCPWorkspace, workbenchApi as api } from '@console/lib/api'
import { AccountPage } from '../components/AccountPage'
import { mcpToolLabel } from './mcpToolLabel'
import './mcp-access.css'

export function MCPConsent() {
  const request = useLocation().search.slice(1)
  return <ConsentRequest key={request} request={request} />
}

function ConsentRequest({ request }: { request: string }) {
  const { t, errorText } = useI18n()
  const [activeId, setActiveId] = useState('')
  const [selections, setSelections] = useState(() => new Map<string, Set<string>>())
  const review = useQuery({ queryKey: ['mcp-consent', request], queryFn: () => api.mcpConsent.review(request), retry: false })
  const workspaces = review.data?.workspaces ?? []
  const active = workspaces.find((workspace) => workspace.id === activeId) ?? workspaces[0]
  const workspaceName = (workspace: MCPWorkspace) => workspace.id === 'personal' ? t('spaces.personal') : workspace.name
  const permissions = workspaces.map((workspace) => ({
    id: workspace.id,
    tools: workspace.tools.filter(({ name }) => selections.get(workspace.id)?.has(name)).map(({ name }) => name),
  })).filter(({ tools }) => tools.length > 0)
  const total = permissions.reduce((count, { tools }) => count + tools.length, 0)
  const response = useMutation({
    mutationFn: (approve: boolean) => api.mcpConsent.respond(request, approve, approve ? permissions : undefined),
    onSuccess: ({ redirectUrl }) => window.location.assign(redirectUrl),
  })
  const busy = response.isPending || response.isSuccess

  return <AccountPage title={t('mcp.consentTitle')} cardClassName="mcp-consent-card">
    {review.isPending && <Spinner />}
    {review.error && <div className="mcp-consent-message" role="alert">
      <p className="field-error">{errorText(review.error)}</p>
      <Button onClick={() => void review.refetch()} disabled={review.isFetching}>{t('common.retry')}</Button>
    </div>}
    {review.data && <>
      <div className="mcp-consent-intro">
        <p>{t('mcp.consentSummary', { name: review.data.clientName })}</p>
        <p className="login-hint">{t('mcp.consentDetails', { host: review.data.redirectHost })}</p>
      </div>
      {active ? <>
        <Field label={t('mcp.workspace')}>
          <Select value={active.id} onChange={(event) => setActiveId(event.target.value)} disabled={busy}>
            {workspaces.map((workspace) => {
              const count = permissions.find(({ id }) => id === workspace.id)?.tools.length ?? 0
              const name = workspaceName(workspace)
              return <option key={workspace.id} value={workspace.id}>{count ? t('mcp.workspaceSelection', { name, count }) : name}</option>
            })}
          </Select>
        </Field>
        <ToolPermissions key={active.id} workspace={active} workspaceName={workspaceName(active)} disabled={busy}
          selected={selections.get(active.id)} onChange={(names) => setSelections((previous) => new Map(previous).set(active.id, names))} />
      </> : <p className="login-hint">{t('mcp.noWorkspaces')}</p>}
      <div className="mcp-consent-actions">
        {response.error && <p role="alert" className="field-error">{errorText(response.error)}</p>}
        <div className="mcp-consent-footer">
          {active && <p className="login-hint" role="status">{t('mcp.totalSelected', { count: total })}</p>}
          <div className="dialog-actions">
            <Button variant="ghost" disabled={busy} onClick={() => response.mutate(false)}>{t('mcp.deny')}</Button>
            <Button variant="primary" disabled={busy || total === 0} onClick={() => response.mutate(true)}>
              {t('mcp.allow')}
            </Button>
          </div>
        </div>
      </div>
    </>}
  </AccountPage>
}

function ToolPermissions({ workspace, workspaceName, disabled, selected, onChange }: {
  workspace: MCPWorkspace
  workspaceName: string
  disabled: boolean
  selected?: ReadonlySet<string>
  onChange: (names: Set<string>) => void
}) {
  const { t } = useI18n()
  const detailsId = useId()
  const count = workspace.tools.filter((tool) => selected?.has(tool.name)).length
  const allSelected = count === workspace.tools.length && count > 0
  return <fieldset className="mcp-permissions" aria-label={workspaceName} disabled={disabled}>
    <div className="mcp-permissions-head">
      <span className="field-label">{t('mcp.tools')}</span>
      {workspace.tools.length > 0 && <label className="mcp-select-all">
        <input type="checkbox" checked={allSelected} aria-label={t('mcp.selectWorkspaceTools', { name: workspaceName })}
          ref={(input) => { if (input) input.indeterminate = count > 0 && !allSelected }}
          onChange={(event) => onChange(new Set(event.target.checked ? workspace.tools.map((tool) => tool.name) : []))} />
        {t('shared.selectAll')}
      </label>}
    </div>
    {workspace.tools.length > 0 ? <div className="mcp-tool-choices">
      {workspace.tools.map((tool, index) => {
        const label = mcpToolLabel(tool, t)
        const note = tool.requiresConversation ? t('mcp.requiresConversation') : label.external ? t('mcp.externalTool') : ''
        const noteId = note ? `${detailsId}-${index}` : undefined
        return <div className="mcp-tool" key={tool.name}>
          <label className="mcp-tool-choice" title={tool.name}>
            <input type="checkbox" aria-labelledby={`${detailsId}-name-${index}`} aria-describedby={noteId}
              checked={selected?.has(tool.name) === true} onChange={(event) => {
                const next = new Set(selected)
                if (event.target.checked) next.add(tool.name)
                else next.delete(tool.name)
                onChange(next)
              }} />
            <span id={`${detailsId}-name-${index}`}>{label.name}</span>
            {noteId && <span className="mcp-tool-note" id={noteId}>{note}</span>}
          </label>
          {(label.external || label.description) && <details className="mcp-tool-info">
            <summary>{t('mcp.toolDetails')}</summary>
            <code>{tool.name}</code>
            {label.description && <p>{label.description}</p>}
          </details>}
        </div>
      })}
    </div> : <p className="login-hint">{t('mcp.noTools')}</p>}
  </fieldset>
}
