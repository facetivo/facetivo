import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import type { DocumentFormat, DocumentNode } from '@console/types'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { Button } from '@console/components/ui'
import { NotePenIcon, PlusIcon } from '@console/components/icons'
import DocumentsPanel from '../../components/documents/DocumentsPanel'
import DocumentEditor from '../../components/documents/DocumentEditor'
import { PhoneMenuButton, useShell } from '../shell/Shell'

// Pages: the tree on the left, the page on the right. The section owns its queries and its
// navigations; the shell only lends the rail and the two measurements.
export function DocsPage() {
  const { t } = useI18n()
  const { user } = useAuth()
  const { id } = useParams()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { toggleNav } = useShell()

  const documentsQuery = useQuery({
    queryKey: ['documents'],
    queryFn: api.listDocuments,
  })
  // The tree is one section per group, so it needs the names of the groups the reader is in.
  const groupsQuery = useQuery({
    queryKey: ['groups', 'mine'],
    queryFn: () => api.listGroups({ pageSize: 100 }),
  })

  // A page is opened by its id: a name is only unique inside one tree.
  const openDocument = (id: string) => navigate(`/doc/${encodeURIComponent(id)}`)

  // A drop: the tree is redrawn from the answer rather than patched, because a move renumbers the
  // siblings it left and the ones it joined, and guessing that locally is how a tree drifts.
  const moveDocument = async (target: string, parentId: string | null, beforeId: string | null) => {
    await api.moveDocument(target, { parentId, beforeId })
    void client.invalidateQueries({ queryKey: ['documents'] })
  }

  // The other kind of move: another home, which is another answer to who may read it. An empty
  // group is the person's own tree, which is how the endpoint spells "take it back out".
  const moveDocumentHome = async (target: string, groupId: string | null) => {
    await api.moveDocument(target, { groupId: groupId ?? '', parentId: null, beforeId: null })
    void client.invalidateQueries({ queryKey: ['documents'] })
  }

  // A page is created before it is named. The name is typed in the editor, so the tree never
  // interrupts anybody with a dialog asking what to call it.
  const createDocument = async (
    parentId: string | null,
    format: DocumentFormat,
    groupId: string | null,
  ) => {
    const { document: created } = await api.createDocument({ title: '', parentId, format, groupId })
    void client.invalidateQueries({ queryKey: ['documents'] })
    openDocument(created.id)
  }

  // Deleting belongs to the tree, so this has to answer the question the tree cannot: where the
  // page in front of the reader goes when the page itself is gone.
  const deleteDocument = async (node: DocumentNode) => {
    await api.deleteDocument(node.id, node.version)
    void client.invalidateQueries({ queryKey: ['documents'] })
    if (node.id === id) navigate('/doc')
  }

  return (
    <>
      <div className="wb-panel">
        <DocumentsPanel
          items={documentsQuery.data?.items ?? []}
          loading={documentsQuery.isPending}
          activeId={id ?? null}
          groups={(groupsQuery.data?.items ?? []).map((group) => ({
            id: group.id,
            name: group.name,
          }))}
          onSelect={openDocument}
          onNew={(parentId, format, groupId) => void createDocument(parentId, format, groupId)}
          onMove={(target, parentId, beforeId) => void moveDocument(target, parentId, beforeId)}
          onMoveHome={moveDocumentHome}
          viewerId={user?.id ?? null}
          onDelete={deleteDocument}
          onCollapse={toggleNav}
        />
      </div>
      <main className="wb-main">
        <PhoneMenuButton floating />
        {id ? (
          <DocumentEditor key={id} id={id} onSaved={() => undefined} />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <NotePenIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('docs.landingTitle')}</h1>
            <p className="ag-empty-text">{t('docs.landingText')}</p>
            <Button
              variant="primary"
              icon={<PlusIcon size={14} />}
              onClick={() => void createDocument(null, 'markdown', null)}
            >
              {t('docs.new')}
            </Button>
          </div>
        )}
      </main>
    </>
  )
}
