import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, EmptyState, IconButton, Modal, TableSkeleton } from '@console/components/ui'
import { PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import type { Group } from '@console/types'
import { GroupDialog } from './GroupDialog'

// Groups are a small set; the list scrolls instead of paginating. The server
// caps a page at 100, so the answer is fetched in one call and anything beyond
// that is reported rather than silently hidden.
const PAGE_SIZE = 100

export function GroupsTab({ onCreate }: { onCreate: () => void }) {
  const { t, errorText } = useI18n()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [editTarget, setEditTarget] = useState<Group | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Group | null>(null)

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(search.trim()), 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const listQuery = useQuery({
    queryKey: ['groups', { debounced }],
    queryFn: () =>
      api.listGroups({ q: debounced || undefined, page: 1, pageSize: PAGE_SIZE }),
  })

  const deleteMutation = useMutation({
    mutationFn: (target: Group) => api.deleteGroup(target.id, target.version),
    onSuccess: (_data, target) => {
      push('success', t('access.groupDeleted'), target.name)
      setDeleteTarget(null)
      queryClient.invalidateQueries({ queryKey: ['groups'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
    },
    onError: (error) => {
      push('error', t('access.saveFailed'), errorText(error))
    },
  })

  const groups = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0

  return (
    <div className="access-tab">
      <div className="access-toolbar">
        <div className="search-box">
          <SearchIcon size={15} className="search-icon" />
          <input
            className="search-input"
            placeholder={t('access.searchGroups')}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            aria-label={t('access.searchGroups')}
          />
        </div>
        <Button
          variant="secondary"
          icon={<PlusIcon size={13} />}
          onClick={onCreate}
        >
          {t('access.createGroup')}
        </Button>
      </div>

      {listQuery.isPending ? (
        <TableSkeleton rows={4} columns={2} />
      ) : groups.length === 0 ? (
        <EmptyState
          title={debounced ? t('access.noResults') : t('access.groupsEmpty')}
          description={debounced ? '' : t('groups.emptyDescription')}
        />
      ) : (
        <div className="access-list">
          {groups.map((group) => (
            <div className="access-row" key={group.id} onClick={() => setEditTarget(group)}>
              <button
                type="button"
                className="access-row-main"
                onClick={(event) => {
                  event.stopPropagation()
                  setEditTarget(group)
                }}
              >
                <span className="access-row-name">{group.name}</span>
                {group.everyone || group.description ? (
                  <span className="access-row-meta">
                    {group.everyone ? `${t('access.everyoneBadge')} · ` : ''}
                    {group.description}
                  </span>
                ) : null}
              </button>
              <IconButton
                label={`${t('common.delete')} ${group.name}`}
                onClick={(event) => {
                  event.stopPropagation()
                  setDeleteTarget(group)
                }}
              >
                <TrashIcon size={14} />
              </IconButton>
            </div>
          ))}
          {total > groups.length ? (
            <p className="field-hint">
              {t('access.truncated', { shown: groups.length, total })}
            </p>
          ) : null}
        </div>
      )}

      <GroupDialog
        open={Boolean(editTarget)}
        group={editTarget}
        onClose={() => setEditTarget(null)}
      />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title={t('access.deleteGroupTitle')}
        description={deleteTarget?.name}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleteTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="modal-copy">{t('access.deleteGroupBody')}</p>
      </Modal>
    </div>
  )
}
