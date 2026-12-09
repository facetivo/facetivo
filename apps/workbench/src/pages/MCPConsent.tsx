import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useLocation } from 'react-router-dom'
import { Button, Field, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { type MCPGrantDuration, type MCPWorkspaceSelection, workbenchApi as api } from '@console/lib/api'
import { AccountPage } from '../components/AccountPage'
import { mcpGrantedWorkspaces, MCPWorkspacePicker } from './MCPWorkspacePicker'

export function MCPConsent() {
  const request = useLocation().search.slice(1)
  return <ConsentRequest key={request} request={request} />
}

function ConsentRequest({ request }: { request: string }) {
  const { t, errorText } = useI18n()
  const [duration, setDuration] = useState<MCPGrantDuration>('renewable')
  const [selection, setSelection] = useState<MCPWorkspaceSelection[]>([])
  const review = useQuery({ queryKey: ['mcp-consent', request], queryFn: () => api.mcpConsent.review(request), retry: false })
  const workspaces = review.data?.workspaces ?? []
  const permissions = mcpGrantedWorkspaces(workspaces, selection)
    .map(({ id, tools }) => ({ id, tools: tools.map(({ name }) => name) }))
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
      <div className="mcp-consent-body">
        <div className="mcp-consent-intro">
          <p>{t('mcp.consentSummary', { name: review.data.clientName })}</p>
          <p className="login-hint">{t('mcp.consentDetails', { host: review.data.redirectHost })}</p>
        </div>
        <MCPWorkspacePicker workspaces={workspaces} selection={selection} onChange={setSelection} disabled={busy} />
      </div>
      <div className="mcp-consent-controls">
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
        <div className="mcp-consent-footer">
          {response.error && <p role="alert" className="field-error">{errorText(response.error)}</p>}
          {workspaces.length > 0 && <p className="login-hint" role="status">{selectionSummary}</p>}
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
