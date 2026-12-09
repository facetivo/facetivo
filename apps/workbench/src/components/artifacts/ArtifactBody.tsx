import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Spinner } from '@console/components/ui'
import DocumentEditor from '../documents/DocumentEditor'

export default function ArtifactBody({ documentId, scope, homeKey, readOnly, showOpenDocument }: {
  documentId: string; scope: string; homeKey: string; readOnly?: boolean; showOpenDocument?: boolean
}) {
  const { t, errorText } = useI18n()
  const client = useQueryClient()
  const [removed, setRemoved] = useState<string>()
  const page = useQuery({ queryKey: ['document', documentId, scope], queryFn: () => api.getDocument(documentId) })
  const [ready, setReady] = useState<{ scope: string; data: typeof page.data } | null>(null)
  useEffect(() => {
    if (!page.data || (page.data.document.groupId ?? '') !== homeKey) return
    // Seed the editor's shared ID-based cache with the current account's authorized response to avoid showing a previous account's draft.
    client.setQueryData(['document', documentId], page.data)
    setReady({ scope, data: page.data })
  }, [client, documentId, scope, homeKey, page.data])
  if (removed === documentId) return <p role="status">{t('docs.unpublishedPageRemoved')}</p>
  if (page.isPending) return <Spinner />
  if (page.isError) return <div role="alert">{errorText(page.error)}
    <button type="button" onClick={() => void page.refetch()}>{t('workbench.loadRetry')}</button></div>
  if ((page.data.document.groupId ?? '') !== homeKey) return <p role="alert">{t('workbench.artifactNotFound')}</p>
  if (ready?.scope !== scope || ready.data !== page.data) return <Spinner />
  return <DocumentEditor key={`${scope}:${documentId}`} id={documentId} variant="panel" readOnly={readOnly}
    showOpenDocument={showOpenDocument} onRemoved={() => setRemoved(documentId)} onSaved={() => void page.refetch()} />
}
