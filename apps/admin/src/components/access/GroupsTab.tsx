import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  EmptyState,
  IconButton,
  Modal,
  Pagination,
  TableSkeleton,
} from '@console/components/ui'
import { PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import type { Group } from '@console/types'
import { GroupDialog } from './GroupDialog'
import '../resource-list.css'

const PAGE_SIZE = 20

export function GroupsTab({ onCreate }: { onCreate: () => void }) {
  const { t, errorText } = useI18n()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [page, setPage] = useState(1)
  const [editTarget, setEditTarget] = useState<Group | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Group | null>(null)

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebounced(search.trim())
      setPage(1)
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const listQuery = useQuery({
    queryKey: ['groups', { debounced, page }],
    queryFn: () => api.listGroups({ q: debounced || undefined, page, pageSize: PAGE_SIZE }),
    placeholderData: keepPreviousData,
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
  const updating = Boolean(listQuery.data) && (search.trim() !== debounced || listQuery.isPlaceholderData)
  const clearFilters = () => {
    setSearch('')
    setDebounced('')
    setPage(1)
  }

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
      {updating ? <p className="field-hint" role="status">{t('access.groupResultsUpdating')}</p> : null}

      {listQuery.isPending ? (
        <TableSkeleton rows={4} columns={2} />
      ) : listQuery.isError ? (
        <p className="field-error" role="alert">
          {errorText(listQuery.error)} <Button size="sm" onClick={() => void listQuery.refetch()}>{t('common.retry')}</Button>
        </p>
      ) : groups.length === 0 ? (
        updating ? null : <EmptyState
          title={debounced ? t('access.noResults') : t('access.groupsEmpty')}
          description={debounced ? '' : t('groups.emptyDescription')}
          action={debounced ? <Button size="sm" onClick={clearFilters}>{t('common.clearFilters')}</Button> : undefined}
        />
      ) : (
        <div className="access-list admin-resource-list" aria-busy={updating}>
          {groups.map((group) => (
            <div className="access-row access-row-clickable admin-resource-row" key={group.id}>
              <button
                type="button"
                className="access-row-main"
                onClick={(event) => {
                  event.stopPropagation()
                  setEditTarget(group)
                }}
              >
                <span className="admin-resource-identity">
                  <span className="access-row-name admin-resource-name" title={group.name}>{group.name}</span>
                </span>
                {group.everyone ? <span className="access-chip">{t('access.everyoneBadge')}</span> : null}
                {group.description ? <span className="access-row-meta admin-resource-description" title={group.description}>{group.description}</span> : null}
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
        </div>
      )}

      {total > 0 && !updating ? (
        <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
      ) : null}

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
