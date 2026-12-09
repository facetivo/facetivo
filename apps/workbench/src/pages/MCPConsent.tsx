import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useLocation } from 'react-router-dom'
import { Button, Field, Modal, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { type MCPGrantDuration, type MCPWorkspaceSelection, workbenchApi as api } from '@console/lib/api'
import { AccountPage } from '../components/AccountPage'
import { mcpGrantedWorkspaces, MCPWorkspacePicker } from './MCPWorkspacePicker'
import { mcpToolLabel } from './mcpToolLabel'

export function MCPConsent() {
  const request = useLocation().search.slice(1)
  return <ConsentRequest key={request} request={request} />
}

function ConsentRequest({ request }: { request: string }) {
  const { t, errorText } = useI18n()
  const [duration, setDuration] = useState<MCPGrantDuration>('renewable')
  const [selection, setSelection] = useState<MCPWorkspaceSelection[]>([])
  const [reviewSelected, setReviewSelected] = useState(false)
  const review = useQuery({ queryKey: ['mcp-consent', request], queryFn: () => api.mcpConsent.review(request), retry: false })
  const workspaces = review.data?.workspaces ?? []
  const granted = mcpGrantedWorkspaces(workspaces, selection)
  const permissions = granted.map(({ id, tools }) => ({ id, tools: tools.map(({ name }) => name) }))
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
  const durations = {
    renewable: 'mcp.durationRenewable', '1d': 'mcp.durationOneDay',
    '7d': 'mcp.durationSevenDays', '30d': 'mcp.durationThirtyDays',
  } as const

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
              {Object.entries(durations).map(([key, label]) => <option key={key} value={key}>{t(label)}</option>)}
            </Select>
          </Field>
        </div>}
        <div className="mcp-consent-footer">
          {response.error && <p role="alert" className="field-error">{errorText(response.error)}</p>}
          {workspaces.length > 0 && <div className="mcp-consent-selection">
            <p className="login-hint" role="status">{selectionSummary}</p>
            {total > 0 && <Button variant="ghost" size="sm" disabled={busy} onClick={() => setReviewSelected(true)}>
              {t('mcp.reviewSelection')}
            </Button>}
          </div>}
          <div className="dialog-actions">
            <Button variant="ghost" disabled={busy} onClick={() => response.mutate(false)}>{t('mcp.deny')}</Button>
            <Button variant="primary" disabled={busy || total === 0} onClick={() => response.mutate(true)}>
              {t('mcp.allow')}
            </Button>
          </div>
        </div>
      </div>
      <Modal open={reviewSelected} size="md" title={t('mcp.reviewSelection')} onClose={() => setReviewSelected(false)}
        description={t('mcp.consentSummary', { name: review.data.clientName })}
        footer={<Button onClick={() => setReviewSelected(false)}>{t('common.back')}</Button>}>
        <div className="mcp-consent-review">
          <p className="login-hint">{t('mcp.duration')} · {t(durations[duration])}</p>
          {granted.map(({ id, name, tools }) => <section key={id}>
            <h3>{id === 'personal' ? t('spaces.personal') : name}</h3>
            <ul>{tools.map((tool) => <li key={tool.name}>{mcpToolLabel(tool, t).name}</li>)}</ul>
          </section>)}
        </div>
      </Modal>
    </>}
  </AccountPage>
}
