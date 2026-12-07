import { useId, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useLocation } from 'react-router-dom'
import { Button, Field, Select, Spinner } from '@console/components/ui'
import { ChevronRightIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { type MCPGrantDuration, type MCPWorkspace, workbenchApi as api } from '@console/lib/api'
import { AccountPage } from '../components/AccountPage'
import { mcpToolLabel } from './mcpToolLabel'
import './mcp-access.css'

export function MCPConsent() {
  const request = useLocation().search.slice(1)
  return <ConsentRequest key={request} request={request} />
}

function ConsentRequest({ request }: { request: string }) {
  const { t, errorText } = useI18n()
  const workspacesId = useId()
  const [duration, setDuration] = useState<MCPGrantDuration>('renewable')
  const [selections, setSelections] = useState(() => new Map<string, Set<string>>())
  const review = useQuery({ queryKey: ['mcp-consent', request], queryFn: () => api.mcpConsent.review(request), retry: false })
  const workspaces = review.data?.workspaces ?? []
  const choices = workspaces.map((workspace) => {
    const selected = selections.get(workspace.id)
    const tools = workspace.tools.filter(({ name }) => selected?.has(name)).map(({ name }) => name)
    return { workspace, tools, selected }
  })
  const permissions = choices.flatMap(({ workspace, tools }) => tools.length > 0 ? [{ id: workspace.id, tools }] : [])
  const total = permissions.reduce((count, { tools }) => count + tools.length, 0)
  const selectionSummary = permissions.length > 1
    ? t('mcp.totalSelectedWorkspaces', { workspaces: permissions.length, count: total })
    : t('mcp.totalSelected', { count: total })
  const response = useMutation({
    mutationFn: (approve: boolean) => approve
      ? api.mcpConsent.respond(request, true, permissions, duration)
      : api.mcpConsent.respond(request, false),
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
      {choices.length > 0 ? <section className="mcp-workspaces" aria-labelledby={workspacesId}>
        <h2 className="field-label" id={workspacesId}>{t('mcp.workspaces')}</h2>
        {choices.map(({ workspace, selected, tools }) => {
          const name = workspace.id === 'personal' ? t('spaces.personal') : workspace.name
          return <details className="mcp-workspace" key={workspace.id} open={choices.length === 1 || undefined}>
            <summary>
              <ChevronRightIcon size={14} aria-hidden="true" />
              <strong>{name}</strong>
              <span className="mcp-workspace-count" data-selected={tools.length > 0 || undefined}>
                {t('mcp.workspaceSelectionCount', { count: tools.length })}
              </span>
            </summary>
            <ToolPermissions workspace={workspace} workspaceName={name} disabled={busy} count={tools.length}
              selected={selected} onChange={(names) => setSelections((previous) => new Map(previous).set(workspace.id, names))} />
          </details>
        })}
      </section> : <p className="login-hint">{t('mcp.noWorkspaces')}</p>}
      {workspaces.some(({ tools }) => tools.length > 0) && <div className="mcp-consent-duration">
        <Field label={t('mcp.duration')} hint={t(duration === 'renewable' ? 'mcp.durationRenewableHint' : 'mcp.durationFixedHint')}>
          <Select value={duration} disabled={busy} onChange={(event) => setDuration(event.target.value as MCPGrantDuration)}>
            <option value="renewable">{t('mcp.durationRenewable')}</option>
            <option value="1d">{t('mcp.durationOneDay')}</option>
            <option value="7d">{t('mcp.durationSevenDays')}</option>
            <option value="30d">{t('mcp.durationThirtyDays')}</option>
          </Select>
        </Field>
      </div>}
      <div className="mcp-consent-actions">
        {response.error && <p role="alert" className="field-error">{errorText(response.error)}</p>}
        <div className="mcp-consent-footer">
          {choices.length > 0 && <p className="login-hint" role="status">{selectionSummary}</p>}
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

function ToolPermissions({ workspace, workspaceName, disabled, count, selected, onChange }: {
  workspace: MCPWorkspace
  workspaceName: string
  disabled: boolean
  count: number
  selected?: ReadonlySet<string>
  onChange: (names: Set<string>) => void
}) {
  const { t } = useI18n()
  const detailsId = useId()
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
