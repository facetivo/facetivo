import { useI18n } from '@console/i18n'
import { Spinner } from '@console/components/ui'
import DocumentEditor from '../documents/DocumentEditor'

// What a tab shows once a document is chosen: the editor, or the reason there is none. Both
// the phone route and the desktop dock render this, so the two cannot disagree.
export default function ArtifactBody({ documentId, loading, known, error }: {
  documentId: string
  loading: boolean
  known: boolean
  error: unknown
}) {
  const { t, errorText } = useI18n()
  if (loading) return <Spinner />
  if (known) return <DocumentEditor key={documentId} id={documentId} variant="panel" onSaved={() => undefined} />
  return <p role="alert">{error ? errorText(error) : t('workbench.artifactNotFound')}</p>
}
