import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Button, Modal, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, type MCPWorkspace, type MCPWorkspaceSelection, workbenchApi as api } from '@console/lib/api'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { mcpGrantedWorkspaces, MCPWorkspacePicker } from '../MCPWorkspacePicker'

export function MCPGrantPermissions({ userId, grantId, clientName, onClose, onMissing, onSave }: {
  userId: string
  grantId: string
  clientName: string
  onClose: () => void
  onMissing: () => void
  onSave: (workspaces: MCPWorkspace[]) => void
}) {
  const { t, errorText } = useI18n()
  const [draft, setDraft] = useState<MCPWorkspaceSelection[]>()
  const [discarding, setDiscarding] = useState(false)
  const review = useQuery({
    queryKey: ['mcp-grant-permissions', userId, grantId],
    queryFn: () => api.mcpGrants.permissions(grantId),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const workspaces = review.data?.workspaces ?? []
  const saved = review.data?.selection ?? []
  const selection = draft ?? saved
  const granted = mcpGrantedWorkspaces(workspaces, selection)
  const savedGrants = draft ? mcpGrantedWorkspaces(workspaces, saved) : granted
  const dirty = granted.length !== savedGrants.length || granted.some(({ id, tools }, index) => {
    const original = savedGrants[index]
    return id !== original.id || tools.length !== original.tools.length ||
      tools.some((tool, toolIndex) => tool.name !== original.tools[toolIndex].name)
  })
  const save = useMutation({
    mutationFn: (chosen: MCPWorkspace[]) => api.mcpGrants.updatePermissions(grantId,
      chosen.map(({ id, tools }) => ({ id, tools: tools.map(({ name }) => name) }))),
    onSuccess: (_, chosen) => onSave(chosen),
  })
  const missing = [review.error, save.error].some((error) => error instanceof ApiError && error.status === 404)
  const close = () => {
    if (missing) onMissing()
    else if (dirty) setDiscarding(true)
    else onClose()
  }

  return <><Modal open size="xl" title={t('mcp.editPermissions')} description={t('mcp.consentSummary', { name: clientName })}
    onClose={close} busy={save.isPending} footer={missing
      ? <Button onClick={close}>{t('common.close')}</Button>
      : <div className="mcp-edit-footer">
        {save.error && <p className="field-error" role="alert">{errorText(save.error)}</p>}
        <div className="dialog-actions">
          <Button variant="ghost" disabled={save.isPending} onClick={close}>{t('common.cancel')}</Button>
          <Button variant="primary" disabled={granted.length === 0} loading={save.isPending} onClick={() => save.mutate(granted)}>
            {t('common.saveChanges')}
          </Button>
        </div>
      </div>}>
    {missing ? <p className="field-error" role="alert">{t('mcp.missingGrant')}</p> : <div className="mcp-edit-content">
      {review.isPending && <div className="mcp-edit-loading" role="status"><Spinner />{t('mcp.loadingPermissions')}</div>}
      {review.error && <div className="mcp-management-error">
        <p className="field-error" role="alert">{errorText(review.error)}</p>
        <Button disabled={review.isFetching} onClick={() => void review.refetch()}>{t('common.retry')}</Button>
      </div>}
      {review.data && <>
        <MCPWorkspacePicker workspaces={workspaces} selection={selection} onChange={setDraft} disabled={save.isPending} />
        {granted.length === 0 && <p className="field-hint" role="status">{t('mcp.editPermissionsEmpty')}</p>}
      </>}
    </div>}
  </Modal>
    <DiscardChangesDialog open={discarding} onKeepEditing={() => setDiscarding(false)} onDiscard={onClose} />
  </>
}
