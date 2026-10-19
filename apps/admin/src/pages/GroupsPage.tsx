import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Avatar,
  Button,
  EmptyState,
  Field,
  IconButton,
  Input,
  Menu,
  Modal,
  Pagination,
  RoleBadge,
  StatusBadge,
  TableSkeleton,
  cn,
} from '../components/ui'
import { PlusIcon, SearchIcon, TrashIcon, UsersIcon } from '../components/icons'
import { useI18n } from '../i18n'
import { ApiError, api } from '../lib/api'
import { useAuth } from '../state/auth'
import { useToast } from '../state/toast'
import type { CreateGroupPayload, Group, UpdateGroupPayload, User } from '../types'

const PAGE_SIZE = 20

export function GroupsPage() {
  const { user: actor } = useAuth()
  const { push } = useToast()
  const { t, date, errorText } = useI18n()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [page, setPage] = useState(1)

  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState<Group | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Group | null>(null)
  const [membersTarget, setMembersTarget] = useState<Group | null>(null)

  const canManage = actor ? actor.role !== 'member' : false

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedSearch(search.trim())
      setPage(1)
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const groupsQuery = useQuery({
    queryKey: ['groups', { debouncedSearch, page }],
    queryFn: () => api.listGroups({ q: debouncedSearch || undefined, page, pageSize: PAGE_SIZE }),
    placeholderData: keepPreviousData,
  })

  const invalidate = () => {
    queryClient.invalidateQueries({ queryKey: ['groups'] })
    queryClient.invalidateQueries({ queryKey: ['overview'] })
    queryClient.invalidateQueries({ queryKey: ['group-members'] })
  }

  const createMutation = useMutation({
    mutationFn: (payload: CreateGroupPayload) => api.createGroup(payload),
    onSuccess: (result) => {
      push('success', t('groups.createdToast'), result.group.name)
      setCreating(false)
      invalidate()
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpdateGroupPayload }) =>
      api.updateGroup(id, payload),
    onSuccess: (result) => {
      push('success', t('groups.updatedToast'), result.group.name)
      setEditing(null)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) {
        push('error', t('groups.conflictToast'), t('groups.conflictDescription'))
        invalidate()
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (target: Group) => api.deleteGroup(target.id, target.version),
    onSuccess: () => {
      push('success', t('groups.deletedToast'), t('groups.deletedDescription'))
      setDeleteTarget(null)
      invalidate()
    },
    onError: (error) => {
      push('error', t('groups.deleteFailed'), errorText(error))
    },
  })

  const rows = groupsQuery.data?.items ?? []
  const total = groupsQuery.data?.total ?? 0

  return (
    <>
      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder={t('groups.searchPlaceholder')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label={t('groups.searchLabel')}
              />
            </div>
          </div>

          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              onClick={() => setCreating(true)}
              disabled={!canManage}
              title={canManage ? undefined : t('groups.disabledHint')}
            >
              {t('groups.new')}
            </Button>
          </div>
        </div>

        <div className="table-card">
          <div className="table-scroll">
            <table className="table table-groups">
              <thead>
                <tr>
                  <th>{t('groups.colGroup')}</th>
                  <th>{t('common.description')}</th>
                  <th className="cell-number">{t('common.members')}</th>
                  <th>{t('users.colCreated')}</th>
                  <th aria-label={t('common.actions')} />
                </tr>
              </thead>
              <tbody>
                {groupsQuery.isPending ? (
                  <tr>
                    <td colSpan={5} className="table-state">
                      <TableSkeleton rows={4} columns={4} />
                    </td>
                  </tr>
                ) : rows.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="table-state">
                      <EmptyState
                        title={
                          debouncedSearch ? t('groups.emptyFilteredTitle') : t('groups.emptyTitle')
                        }
                        description={
                          debouncedSearch
                            ? t('groups.emptyFilteredDescription')
                            : t('groups.emptyDescription')
                        }
                        action={
                          debouncedSearch ? undefined : (
                            <Button
                              variant="primary"
                              size="sm"
                              disabled={!canManage}
                              onClick={() => setCreating(true)}
                            >
                              {t('groups.new')}
                            </Button>
                          )
                        }
                      />
                    </td>
                  </tr>
                ) : (
                  rows.map((row) => (
                    <tr key={row.id} className="row-clickable" onClick={() => setMembersTarget(row)}>
                      <td>
                        <span className="cell-user">
                          <span className="group-mark" aria-hidden="true">
                            <UsersIcon size={13} />
                          </span>
                          <span className="cell-name">{row.name}</span>
                        </span>
                      </td>
                      <td className={cn('cell-muted', !row.description && 'cell-empty')}>
                        {row.description || '—'}
                      </td>
                      <td className="cell-number">{row.memberCount}</td>
                      <td className="cell-muted">{date(row.createdAt)}</td>
                      <td className="cell-actions" onClick={(event) => event.stopPropagation()}>
                        <Menu
                          label={t('groups.actionsFor', { name: row.name })}
                          items={[
                            {
                              label: t('groups.manageMembers'),
                              icon: <UsersIcon size={14} />,
                              onSelect: () => setMembersTarget(row),
                            },
                            {
                              label: t('groups.edit'),
                              disabled: !canManage,
                              onSelect: () => setEditing(row),
                            },
                            {
                              label: t('groups.delete'),
                              icon: <TrashIcon size={14} />,
                              tone: 'danger',
                              disabled: !canManage,
                              onSelect: () => setDeleteTarget(row),
                            },
                          ]}
                        />
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>

        {total > 0 ? (
          <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
        ) : null}
      </div>

      <GroupFormModal
        open={creating || Boolean(editing)}
        group={editing}
        pending={createMutation.isPending || updateMutation.isPending}
        error={(createMutation.error ?? updateMutation.error) as ApiError | null}
        onClose={() => {
          setCreating(false)
          setEditing(null)
          createMutation.reset()
          updateMutation.reset()
        }}
        onSubmit={async (name, description) => {
          if (editing) {
            const payload: UpdateGroupPayload = { expectedVersion: editing.version }
            if (name !== editing.name) payload.name = name
            if (description !== editing.description) payload.description = description
            await updateMutation.mutateAsync({ id: editing.id, payload })
          } else {
            await createMutation.mutateAsync({ name, description })
          }
        }}
      />

      <MembersModal group={membersTarget} canManage={canManage} onClose={() => setMembersTarget(null)} />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title={t('groups.deleteTitle')}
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
              {t('groups.delete')}
            </Button>
          </>
        }
      >
        <p className="modal-copy">{t('groups.deleteBody')}</p>
      </Modal>
    </>
  )
}

function GroupFormModal({
  open,
  group,
  pending,
  error,
  onClose,
  onSubmit,
}: {
  open: boolean
  group: Group | null
  pending: boolean
  error: ApiError | null
  onClose: () => void
  onSubmit: (name: string, description: string) => Promise<void>
}) {
  const { t, fieldText } = useI18n()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [localError, setLocalError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    setName(group?.name ?? '')
    setDescription(group?.description ?? '')
    setLocalError(null)
  }, [open, group])

  const submit = async () => {
    if (!name.trim()) {
      setLocalError(t('groups.nameRequired'))
      return
    }
    setLocalError(null)
    try {
      await onSubmit(name.trim(), description.trim())
    } catch {
      // The mutation error is rendered from props.
    }
  }

  const serverFields = fieldText(error)

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={group ? t('groups.edit') : t('groups.new')}
      description={
        group
          ? t('groups.formEditDescription', { version: group.version })
          : t('groups.formNewDescription')
      }
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={pending}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={pending} onClick={submit}>
            {group ? t('common.saveChanges') : t('groups.create')}
          </Button>
        </>
      }
    >
      <div className="form-stack">
        <Field label={t('groups.name')} htmlFor="group-name" error={localError ?? serverFields.name}>
          <Input
            id="group-name"
            value={name}
            placeholder={t('groups.namePlaceholder')}
            invalid={Boolean(localError ?? serverFields.name)}
            onChange={(event) => setName(event.target.value)}
            autoComplete="off"
          />
        </Field>
        <Field
          label={t('common.description')}
          htmlFor="group-description"
          hint={t('groups.descriptionHint')}
          error={serverFields.description}
        >
          <Input
            id="group-description"
            value={description}
            placeholder={t('groups.descriptionPlaceholder')}
            invalid={Boolean(serverFields.description)}
            onChange={(event) => setDescription(event.target.value)}
            autoComplete="off"
          />
        </Field>
      </div>
    </Modal>
  )
}

function MembersModal({
  group,
  canManage,
  onClose,
}: {
  group: Group | null
  canManage: boolean
  onClose: () => void
}) {
  const { push } = useToast()
  const { t, errorText } = useI18n()
  const queryClient = useQueryClient()
  const [addSearch, setAddSearch] = useState('')
  const [debounced, setDebounced] = useState('')

  useEffect(() => {
    setAddSearch('')
    setDebounced('')
  }, [group?.id])

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(addSearch.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [addSearch])

  const membersQuery = useQuery({
    queryKey: ['group-members', group?.id],
    queryFn: () => api.groupMembers(group!.id),
    enabled: Boolean(group),
  })

  const candidates = useQuery({
    queryKey: ['users', { q: debounced, pageSize: 8 }],
    queryFn: () => api.listUsers({ q: debounced || undefined, pageSize: 8 }),
    enabled: Boolean(group) && debounced.length > 0,
  })

  const refresh = () => {
    queryClient.invalidateQueries({ queryKey: ['group-members', group?.id] })
    queryClient.invalidateQueries({ queryKey: ['groups'] })
    queryClient.invalidateQueries({ queryKey: ['overview'] })
  }

  const addMutation = useMutation({
    mutationFn: (userId: string) => api.addGroupMember(group!.id, userId),
    onSuccess: () => {
      refresh()
      setAddSearch('')
      setDebounced('')
    },
    onError: (error) => {
      push('error', t('groups.addFailed'), errorText(error))
    },
  })

  const removeMutation = useMutation({
    mutationFn: (userId: string) => api.removeGroupMember(group!.id, userId),
    onSuccess: () => refresh(),
    onError: (error) => {
      push('error', t('groups.removeFailed'), errorText(error))
    },
  })

  const members = membersQuery.data?.items ?? []
  const memberIds = new Set(members.map((member) => member.id))
  const suggestions = (candidates.data?.items ?? []).filter((user) => !memberIds.has(user.id))

  return (
    <Modal
      open={Boolean(group)}
      onClose={onClose}
      size="wide"
      title={group?.name ?? t('groups.members')}
      description={
        group
          ? t(members.length === 1 ? 'groups.memberCountOne' : 'groups.memberCountOther', {
              count: members.length,
            })
          : undefined
      }
    >
      <div className="member-panel">
        {canManage ? (
          <div className="member-add">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder={t('groups.addPlaceholder')}
                value={addSearch}
                onChange={(event) => setAddSearch(event.target.value)}
                aria-label={t('groups.addLabel')}
              />
            </div>

            {debounced ? (
              <div className="member-results">
                {candidates.isPending ? (
                  <p className="field-hint">{t('groups.searching')}</p>
                ) : suggestions.length === 0 ? (
                  <p className="field-hint">{t('groups.noCandidates', { query: debounced })}</p>
                ) : (
                  suggestions.map((user) => (
                    <button
                      key={user.id}
                      type="button"
                      className="member-result"
                      onClick={() => addMutation.mutate(user.id)}
                      disabled={addMutation.isPending}
                    >
                      <Avatar name={user.name} size={22} />
                      <span className="member-result-name">{user.name}</span>
                      <span className="cell-handle">@{user.username}</span>
                      <PlusIcon size={13} />
                    </button>
                  ))
                )}
              </div>
            ) : null}
          </div>
        ) : null}

        {membersQuery.isPending ? (
          <TableSkeleton rows={4} columns={3} />
        ) : members.length === 0 ? (
          <EmptyState
            title={t('groups.noMembers')}
            description={
              canManage ? t('groups.noMembersCanManage') : t('groups.noMembersReadOnly')
            }
          />
        ) : (
          <ul className="member-list">
            {members.map((member) => (
              <MemberRow
                key={member.id}
                member={member}
                canManage={canManage}
                removing={removeMutation.isPending && removeMutation.variables === member.id}
                onRemove={() => removeMutation.mutate(member.id)}
              />
            ))}
          </ul>
        )}
      </div>
    </Modal>
  )
}

function MemberRow({
  member,
  canManage,
  removing,
  onRemove,
}: {
  member: User
  canManage: boolean
  removing: boolean
  onRemove: () => void
}) {
  const { t } = useI18n()
  return (
    <li className="member-row">
      <Avatar name={member.name} size={26} />
      <span className="member-row-name">{member.name}</span>
      <span className="cell-handle">@{member.username}</span>
      <RoleBadge role={member.role} />
      <StatusBadge status={member.status} />
      {canManage ? (
        <IconButton
          label={t('groups.removeMember', { name: member.name })}
          onClick={onRemove}
          disabled={removing}
        >
          <TrashIcon size={14} />
        </IconButton>
      ) : (
        <span />
      )}
    </li>
  )
}
