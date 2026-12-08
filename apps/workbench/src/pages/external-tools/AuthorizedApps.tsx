import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, IconButton, Modal, Spinner } from '@console/components/ui'
import { ConnectorIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { ExternalToolAuthorization } from '@console/types'
import { useSpace } from '../../state/space'
import { externalToolKeys } from './externalToolsModel'
import './tool-connections.css'

export function AuthorizedApps({ onClose }: { onClose: () => void }) {
  const { t, errorText } = useI18n()
  const cache = useQueryClient()
  const space = useSpace()
  const applications = useQuery({ queryKey: externalToolKeys.authorizations, queryFn: api.externalToolAuthorizations })
  const [selected, setSelected] = useState<ExternalToolAuthorization>()
  const [revoking, setRevoking] = useState(false)
  const [error, setError] = useState('')
  const revoke = async () => {
    if (!selected || revoking) return
    setError('')
    setRevoking(true)
    try {
      await api.revokeExternalToolAuthorization(selected.id)
      setSelected(undefined)
      void cache.invalidateQueries({ queryKey: externalToolKeys.authorizations })
    } catch (problem) { setError(errorText(problem)) }
    finally { setRevoking(false) }
  }

  return <>
    <Modal open size="sm" title={t('externalTools.authorizations')} onClose={onClose}>
      {applications.isPending ? <Spinner /> : applications.isError ? <div role="alert" className="external-tool-error">
        <p>{errorText(applications.error)}</p><Button size="sm" onClick={() => void applications.refetch()}>{t('common.retry')}</Button>
      </div> : !applications.data.items.length ? <p className="field-hint">{t('externalTools.authorizationsEmpty')}</p>
        : <ul className="external-tool-operation-list">
          {applications.data.items.map((item) => {
            const groupName = item.groupId ? space.groups.find((group) => group.id === item.groupId)?.name ?? t('externalTools.teamWorkspace') : t('spaces.personal')
            return <li key={item.id} className="external-tool-operation external-tool-authorization-item">
              <ConnectorIcon size={15} aria-hidden="true" />
              <div className="external-tool-authorization-identity">
                <span>{item.name}</span>
                <small>{groupName}</small>
              </div>
              <IconButton label={`${t('externalTools.revoke')} · ${item.name}`} onClick={() => { setError(''); setSelected(item) }}><TrashIcon size={15} /></IconButton>
            </li>
          })}
        </ul>}
    </Modal>
    {selected ? <Modal open size="sm" title={t('externalTools.revoke')} busy={revoking}
      description={t('externalTools.revokeConfirm', { name: selected.name })} onClose={() => setSelected(undefined)} footer={<>
        <Button variant="ghost" onClick={() => setSelected(undefined)} disabled={revoking}>{t('common.cancel')}</Button>
        <Button variant="danger" onClick={() => void revoke()} loading={revoking}>{t('externalTools.revoke')}</Button>
      </>}>{error ? <p role="alert" className="field-error">{error}</p> : null}</Modal> : null}
  </>
}
