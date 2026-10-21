import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { EmptyState, Modal, Spinner, Tabs } from '@console/components/ui'
import { TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'

// A scratchpad, seen from the outside: memory (a person's, across threads) or notes (a
// thread's own). Same list, same substring match, same actions — the difference is who owns a
// row, which is the whole difference between the two ideas.
/** Inside a conversation the thread's own notes lead; without one there is nothing but memory. */
const defaultScope = (conversationId?: string | null): 'memory' | 'note' =>
  conversationId ? 'note' : 'memory'

interface ScratchpadRow {
  id: string
  content: string
  updatedAt: string
}

export default function ScratchpadDialog({
  open,
  onClose,
  conversationId,
  initialScope,
}: {
  open: boolean
  onClose: () => void
  /** The thread whose notes are in reach; absent leaves only memory to show. */
  conversationId?: string | null
  /** Which row of the list opened it; a conversation defaults to its own notes. */
  initialScope?: 'memory' | 'note'
}) {
  // Both scopes in one place, because they answer one question: what has it been told to keep.
  const [scope, setScope] = useState<'memory' | 'note'>(initialScope ?? defaultScope(conversationId))
  // Opening from the list decides which half is shown; after that the tabs are the reader's.
  useEffect(
    () => setScope(initialScope ?? defaultScope(conversationId)),
    [initialScope, conversationId, open],
  )
  // A thread's notes cannot be shown without a thread, so the tab is not offered without one.
  const active = conversationId ? scope : 'memory'
  const notes = active === 'note'
  const { t, relative, errorText } = useI18n()
  const queryClient = useQueryClient()
  const { push } = useToast()
  // Reading is the reader's own list; writing is a capability. A member who can open this
  // still sees what is remembered — and no field that would answer 403.
  const { can } = useAuth()
  const canWrite = can('ai:memories:write')
  const [search, setSearch] = useState('')

  // One list, two owners: the dialog only ever needs the three fields a row shows.
  const rows = useQuery<ScratchpadRow[]>({
    queryKey: [notes ? 'notes' : 'memories', conversationId ?? '', search],
    queryFn: async () => {
      const page = notes
        ? await api.listNotes(conversationId!, search)
        : await api.listMemories(search)
      return page.items.map((item) => ({
        id: item.id,
        content: item.content,
        updatedAt: item.updatedAt,
      }))
    },
    enabled: open,
  })

  const refresh = () =>
    void queryClient.invalidateQueries({ queryKey: [notes ? 'notes' : 'memories'] })

  const remove = useMutation({
    mutationFn: (id: string) =>
      notes ? api.deleteNote(conversationId!, id) : api.deleteMemory(id),
    onSuccess: refresh,
    onError: (error) =>
      push(
        'error',
        notes ? t('workbench.noteRemoveFailed') : t('workbench.memoryRemoveFailed'),
        errorText(error),
      ),
  })

  const items = rows.data ?? []
  const copy = notes ? 'workbench.note' : 'workbench.memory'

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={t(`${copy}` as 'workbench.memory')}
      description={t(`${copy}Description` as 'workbench.memoryDescription')}
      // Wider than a form: what is being read here is prose, and the whole point of the list is
      // that a note does not have to be scrolled through one narrow column at a time.
      size="lg"
    >
      <div className="wb-pad">
        {conversationId ? (
          <Tabs
            value={active}
            onChange={setScope}
            label={t('workbench.memory')}
            items={[
              { value: 'note', label: t('workbench.note') },
              { value: 'memory', label: t('workbench.memory') },
            ]}
          />
        ) : null}
        <input
          className="wb-pad-search"
          value={search}
          placeholder={t(`${copy}Search` as 'workbench.memorySearch')}
          onChange={(event) => setSearch(event.target.value)}
        />

        {/* A fixed height, so switching between an empty list and a full one does not move the
            dialog — and the scrollbar gutter is reserved, so it does not narrow the entries
            either. */}
        <div className="wb-pad-listbox">
          {rows.isPending ? (
            <div className="wb-pad-blank">
              <Spinner />
            </div>
          ) : items.length === 0 ? (
            <EmptyState
              title={
                search
                  ? t(`${copy}NoMatch` as 'workbench.memoryNoMatch')
                  : t(`${copy}Empty` as 'workbench.memoryEmpty')
              }
              description={
                search
                  ? t(`${copy}NoMatchHint` as 'workbench.memoryNoMatchHint')
                  : t(`${copy}EmptyHint` as 'workbench.memoryEmptyHint')
              }
            />
          ) : (
            <ul className="wb-pad-list">
              {items.map((item) => (
                <li key={item.id} className="wb-pad-entry">
                  <span className="wb-pad-rail" aria-hidden="true">
                    <span className="wb-pad-dot" />
                  </span>
                  <div className="wb-pad-body">
                    {/* The moment is the entry's own first line rather than a column beside
                        it: a column would be charged to every line of the note. */}
                    <div className="wb-pad-stamp">
                      <span>{relative(item.updatedAt)}</span>
                      {canWrite ? (
                        <button
                          type="button"
                          className="wb-pad-remove"
                          aria-label={t('common.delete')}
                          disabled={remove.isPending}
                          onClick={() => remove.mutate(item.id)}
                        >
                          <TrashIcon size={13} />
                        </button>
                      ) : null}
                    </div>
                    <p className="wb-pad-text">{item.content}</p>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Modal>
  )
}
