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
import { ApiError, api } from '../lib/api'
import { formatDate } from '../lib/format'
import { useAuth } from '../state/auth'
import { useToast } from '../state/toast'
import type { CreateGroupPayload, Group, UpdateGroupPayload, User } from '../types'

const PAGE_SIZE = 20

export function GroupsPage() {
  const { user: actor } = useAuth()
  const { push } = useToast()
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
      push('success', 'Group created', result.group.name)
      setCreating(false)
      invalidate()
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpdateGroupPayload }) =>
      api.updateGroup(id, payload),
    onSuccess: (result) => {
      push('success', 'Group updated', result.group.name)
      setEditing(null)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) {
        push('error', 'This group changed elsewhere', 'Reload the row and try again.')
        invalidate()
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (target: Group) => api.deleteGroup(target.id, target.version),
    onSuccess: () => {
      push('success', 'Group deleted', 'Membership rows were removed; the accounts stay.')
      setDeleteTarget(null)
      invalidate()
    },
    onError: (error) => {
      push('error', 'Could not delete group', error instanceof ApiError ? error.message : 'Please retry.')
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
                placeholder="Search group name or description"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label="Search groups"
              />
            </div>
          </div>

          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              onClick={() => setCreating(true)}
              disabled={!canManage}
              title={canManage ? undefined : 'Only owners and admins can create groups'}
            >
              New group
            </Button>
          </div>
        </div>

        <div className="table-card">
          <div className="table-scroll">
            <table className="table table-groups">
              <thead>
                <tr>
                  <th>Group</th>
                  <th>Description</th>
                  <th className="cell-number">Members</th>
                  <th>Created</th>
                  <th aria-label="Actions" />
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
                        title={debouncedSearch ? 'No matching groups' : 'No groups yet'}
                        description={
                          debouncedSearch
                            ? 'Try a different search term.'
                            : 'Group accounts so a later grants layer can target them at once.'
                        }
                        action={
                          debouncedSearch ? undefined : (
                            <Button
                              variant="primary"
                              size="sm"
                              disabled={!canManage}
                              onClick={() => setCreating(true)}
                            >
                              New group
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
                      <td className="cell-muted">{formatDate(row.createdAt)}</td>
                      <td className="cell-actions" onClick={(event) => event.stopPropagation()}>
                        <Menu
                          label={`Actions for ${row.name}`}
                          items={[
                            {
                              label: 'Manage members',
                              icon: <UsersIcon size={14} />,
                              onSelect: () => setMembersTarget(row),
                            },
                            {
                              label: 'Edit group',
                              disabled: !canManage,
                              onSelect: () => setEditing(row),
                            },
                            {
                              label: 'Delete group',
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
        title="Delete this group?"
        description={deleteTarget?.name}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleteTarget(null)}>
              Cancel
            </Button>
            <Button
              variant="danger"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              Delete group
            </Button>
          </>
        }
      >
        <p className="modal-copy">
          The group and its membership rows are removed. The accounts themselves are untouched, and
          nothing they can do today depends on this group yet.
        </p>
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
      setLocalError('Name is required.')
      return
    }
    setLocalError(null)
    try {
      await onSubmit(name.trim(), description.trim())
    } catch {
      // The mutation error is rendered from props.
    }
  }

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={group ? 'Edit group' : 'New group'}
      description={group ? `Version ${group.version}` : 'Groups carry no role; they only bundle accounts.'}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button variant="primary" loading={pending} onClick={submit}>
            {group ? 'Save changes' : 'Create group'}
          </Button>
        </>
      }
    >
      <div className="form-stack">
        <Field label="Name" htmlFor="group-name" error={localError ?? error?.fields.name}>
          <Input
            id="group-name"
            value={name}
            placeholder="Platform Core"
            invalid={Boolean(localError ?? error?.fields.name)}
            onChange={(event) => setName(event.target.value)}
            autoComplete="off"
          />
        </Field>
        <Field
          label="Description"
          htmlFor="group-description"
          hint="Optional. Says who the group is for."
          error={error?.fields.description}
        >
          <Input
            id="group-description"
            value={description}
            placeholder="Owners and admins on call"
            invalid={Boolean(error?.fields.description)}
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
      push('error', 'Could not add member', error instanceof ApiError ? error.message : 'Please retry.')
    },
  })

  const removeMutation = useMutation({
    mutationFn: (userId: string) => api.removeGroupMember(group!.id, userId),
    onSuccess: () => refresh(),
    onError: (error) => {
      push('error', 'Could not remove member', error instanceof ApiError ? error.message : 'Please retry.')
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
      title={group?.name ?? 'Members'}
      description={group ? `${members.length} member${members.length === 1 ? '' : 's'}` : undefined}
    >
      <div className="member-panel">
        {canManage ? (
          <div className="member-add">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder="Add by name, username or email"
                value={addSearch}
                onChange={(event) => setAddSearch(event.target.value)}
                aria-label="Search accounts to add"
              />
            </div>

            {debounced ? (
              <div className="member-results">
                {candidates.isPending ? (
                  <p className="field-hint">Searching…</p>
                ) : suggestions.length === 0 ? (
                  <p className="field-hint">No accounts left to add for “{debounced}”.</p>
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
            title="No members"
            description={
              canManage ? 'Search above to add accounts to this group.' : 'This group is empty.'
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
  return (
    <li className="member-row">
      <Avatar name={member.name} size={26} />
      <span className="member-row-name">{member.name}</span>
      <span className="cell-handle">@{member.username}</span>
      <RoleBadge role={member.role} />
      <StatusBadge status={member.status} />
      {canManage ? (
        <IconButton label={`Remove ${member.name}`} onClick={onRemove} disabled={removing}>
          <TrashIcon size={14} />
        </IconButton>
      ) : (
        <span />
      )}
    </li>
  )
}
