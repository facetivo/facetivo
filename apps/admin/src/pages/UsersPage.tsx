import { useEffect, useRef, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { UserDrawer } from '../components/UserDrawer'
import {
  Avatar,
  Button,
  EmptyState,
  Field,
  Input,
  Menu,
  Modal,
  Pagination,
  RoleBadge,
  Select,
  StatusBadge,
  TableSkeleton,
  cn,
} from '../components/ui'
import { ChevronDownIcon, KeyIcon, PlusIcon, SearchIcon, TrashIcon } from '../components/icons'
import { ApiError, api } from '../lib/api'
import { formatDate, relativeTime } from '../lib/format'
import { useAuth } from '../state/auth'
import { useToast } from '../state/toast'
import type { CreateUserPayload, UpdateUserPayload, User } from '../types'

const PAGE_SIZE = 20

export function UsersPage() {
  const { user: actor, applyUser } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const routeUserId = useParams().userId

  const [search, setSearch] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [roleFilter, setRoleFilter] = useState('all')
  const [statusFilter, setStatusFilter] = useState('all')
  const [page, setPage] = useState(1)
  const [sort, setSort] = useState<string>('created_at')
  const [order, setOrder] = useState<'asc' | 'desc'>('desc')

  const [creating, setCreating] = useState(searchParams.get('new') === '1')
  const [editing, setEditing] = useState<User | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null)
  const [resetTarget, setResetTarget] = useState<User | null>(null)

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedSearch(search.trim())
      setPage(1)
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search])

  useEffect(() => {
    if (searchParams.get('new') === '1') setCreating(true)
  }, [searchParams])

  const usersQuery = useQuery({
    queryKey: ['users', { debouncedSearch, roleFilter, statusFilter, page, sort, order }],
    queryFn: () =>
      api.listUsers({
        q: debouncedSearch || undefined,
        role: roleFilter,
        status: statusFilter,
        page,
        pageSize: PAGE_SIZE,
        sort,
        order,
      }),
    placeholderData: keepPreviousData,
  })

  const rolesQuery = useQuery({ queryKey: ['roles'], queryFn: api.roles })

  const routeUser = useQuery({
    queryKey: ['user', routeUserId],
    queryFn: () => api.getUser(routeUserId!),
    enabled: Boolean(routeUserId),
  })

  const lastRouteId = useRef<string | null>(null)

  useEffect(() => {
    if (!routeUserId) {
      lastRouteId.current = null
      return
    }
    if (!routeUser.data || lastRouteId.current === routeUserId) return
    lastRouteId.current = routeUserId
    setEditing(routeUser.data.user)
  }, [routeUserId, routeUser.data])

  const closeDrawer = () => {
    setCreating(false)
    setEditing(null)
    if (routeUserId || searchParams.get('new') === '1') navigate('/users', { replace: true })
  }

  const invalidate = () => {
    queryClient.invalidateQueries({ queryKey: ['users'] })
    queryClient.invalidateQueries({ queryKey: ['overview'] })
    queryClient.invalidateQueries({ queryKey: ['roles'] })
  }

  const createMutation = useMutation({
    mutationFn: api.createUser,
    onSuccess: (result) => {
      push('success', 'Account created', `@${result.user.username}`)
      invalidate()
      closeDrawer()
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpdateUserPayload }) =>
      api.updateUser(id, payload),
    onSuccess: (result) => {
      push('success', 'Changes saved', `@${result.user.username}`)
      if (actor && result.user.id === actor.id) applyUser(result.user)
      invalidate()
      closeDrawer()
    },
    onError: (error, variables) => {
      if (error instanceof ApiError && error.status === 409) {
        push('error', 'This account changed elsewhere', 'Reload the details and try again.')
        queryClient.invalidateQueries({ queryKey: ['user', variables.id] })
        invalidate()
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (target: User) => api.deleteUser(target.id, target.version),
    onSuccess: () => {
      push('success', 'Account deleted', 'Access revoked immediately; record retained for audit.')
      setDeleteTarget(null)
      if (editing) closeDrawer()
      invalidate()
    },
    onError: (error) => {
      push('error', 'Could not delete account', error instanceof ApiError ? error.message : 'Please retry.')
    },
  })

  const resetMutation = useMutation({
    mutationFn: ({ id, password }: { id: string; password: string }) => api.resetPassword(id, password),
  })

  const toggleSort = (column: string) => {
    if (sort === column) {
      setOrder((value) => (value === 'asc' ? 'desc' : 'asc'))
    } else {
      setSort(column)
      setOrder('asc')
    }
    setPage(1)
  }

  const filtersActive = roleFilter !== 'all' || statusFilter !== 'all' || search.trim() !== ''
  const clearFilters = () => {
    setSearch('')
    setRoleFilter('all')
    setStatusFilter('all')
    setPage(1)
  }

  const rows = usersQuery.data?.items ?? []
  const total = usersQuery.data?.total ?? 0

  const handleCreate = async (payload: CreateUserPayload) => {
    await createMutation.mutateAsync(payload)
  }

  const handleUpdate = async (id: string, payload: UpdateUserPayload) => {
    await updateMutation.mutateAsync({ id, payload })
  }

  return (
    <>
      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder="Search name, username or email"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label="Search users"
              />
            </div>

            <div className="segmented" role="group" aria-label="Filter by role">
              <button
                type="button"
                aria-pressed={roleFilter === 'all'}
                onClick={() => {
                  setRoleFilter('all')
                  setPage(1)
                }}
              >
                All
              </button>
              {(rolesQuery.data?.items ?? []).map((role) => (
                <button
                  key={role.key}
                  type="button"
                  aria-pressed={roleFilter === role.key}
                  onClick={() => {
                    setRoleFilter(role.key)
                    setPage(1)
                  }}
                >
                  {role.name}
                </button>
              ))}
            </div>

            <Select
              aria-label="Filter by status"
              value={statusFilter}
              onChange={(event) => {
                setStatusFilter(event.target.value)
                setPage(1)
              }}
            >
              <option value="all">All statuses</option>
              <option value="active">Active</option>
              <option value="invited">Invited</option>
              <option value="suspended">Suspended</option>
            </Select>

            {filtersActive ? (
              <button className="link-quiet" onClick={clearFilters}>
                Clear
              </button>
            ) : null}
          </div>

          <div className="toolbar-actions">
            <Button variant="primary" icon={<PlusIcon size={15} />} onClick={() => setCreating(true)}>
              Add user
            </Button>
          </div>
        </div>

        <div className="table-card">
          <div className="table-scroll">
          <table className="table table-users">
            <thead>
              <tr>
                <th>
                  <SortButton
                    label="User"
                    column="name"
                    sort={sort}
                    order={order}
                    onSort={toggleSort}
                  />
                </th>
                <th>
                  <SortButton
                    label="Username"
                    column="username"
                    sort={sort}
                    order={order}
                    onSort={toggleSort}
                  />
                </th>
                <th>Email</th>
                <th>Role</th>
                <th>Status</th>
                <th>
                  <SortButton
                    label="Last sign-in"
                    column="last_login_at"
                    sort={sort}
                    order={order}
                    onSort={toggleSort}
                  />
                </th>
                <th>
                  <SortButton
                    label="Created"
                    column="created_at"
                    sort={sort}
                    order={order}
                    onSort={toggleSort}
                  />
                </th>
                <th aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {usersQuery.isPending ? (
                <tr>
                  <td colSpan={8} className="table-state">
                    <TableSkeleton rows={6} columns={5} />
                  </td>
                </tr>
              ) : rows.length === 0 ? (
                <tr>
                  <td colSpan={8} className="table-state">
                    <EmptyState
                      title={filtersActive ? 'No matching accounts' : 'No accounts yet'}
                      description={
                        filtersActive
                          ? 'Try a different search term or clear the filters.'
                          : 'Create the first account to start building your team.'
                      }
                      action={
                        filtersActive ? (
                          <button className="link-quiet" onClick={clearFilters}>
                            Clear filters
                          </button>
                        ) : (
                          <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
                            Add user
                          </Button>
                        )
                      }
                    />
                  </td>
                </tr>
              ) : (
                rows.map((row) => {
                  const isSelf = row.id === actor?.id
                  return (
                    <tr
                      key={row.id}
                      className="row-clickable"
                      onClick={() => navigate(`/users/${row.id}`)}
                    >
                      <td>
                        <span className="cell-user">
                          <Avatar name={row.name} size={26} />
                          <span className="cell-name">{row.name}</span>
                          {isSelf ? <span className="self-chip">You</span> : null}
                        </span>
                      </td>
                      <td className="cell-handle">@{row.username}</td>
                      <td className="cell-muted">{row.email || '—'}</td>
                      <td>
                        <RoleBadge role={row.role} />
                      </td>
                      <td>
                        <StatusBadge status={row.status} />
                      </td>
                      <td className="cell-muted">{relativeTime(row.lastLoginAt)}</td>
                      <td className="cell-muted">{formatDate(row.createdAt)}</td>
                      <td className="cell-actions" onClick={(event) => event.stopPropagation()}>
                        <Menu
                          label={`Actions for ${row.name}`}
                          items={[
                            {
                              label: 'Edit account',
                              onSelect: () => navigate(`/users/${row.id}`),
                            },
                            {
                              label: 'Set new password',
                              icon: <KeyIcon size={14} />,
                              onSelect: () => setResetTarget(row),
                            },
                            {
                              label: 'Delete account',
                              icon: <TrashIcon size={14} />,
                              tone: 'danger',
                              disabled: isSelf,
                              onSelect: () => setDeleteTarget(row),
                            },
                          ]}
                        />
                      </td>
                    </tr>
                  )
                })
              )}
            </tbody>
          </table>
        </div>
        </div>

        {total > 0 ? (
          <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
        ) : null}
      </div>

      <UserDrawer
        open={creating || Boolean(editing)}
        mode={creating ? 'create' : 'edit'}
        user={editing ?? undefined}
        roles={rolesQuery.data?.items ?? []}
        actorRole={actor?.role ?? 'member'}
        actorId={actor?.id ?? ''}
        onClose={closeDrawer}
        onCreate={handleCreate}
        onUpdate={handleUpdate}
        onDelete={setDeleteTarget}
        onResetPassword={setResetTarget}
      />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title="Delete this account?"
        description={deleteTarget ? `@${deleteTarget.username}` : undefined}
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
              Delete account
            </Button>
          </>
        }
      >
        <p className="modal-copy">
          {deleteTarget?.name} will lose access immediately. The record stays in the database for audit
          purposes, and neither the username nor the email can be reused.
        </p>
      </Modal>

      <ResetPasswordModal
        target={resetTarget}
        pending={resetMutation.isPending}
        onClose={() => setResetTarget(null)}
        onSubmit={async (password) => {
          if (!resetTarget) return
          await resetMutation.mutateAsync({ id: resetTarget.id, password })
          push('success', 'Password updated', `Share the new password with @${resetTarget.username}.`)
          setResetTarget(null)
        }}
      />
    </>
  )
}

function SortButton({
  label,
  column,
  sort,
  order,
  onSort,
}: {
  label: string
  column: string
  sort: string
  order: 'asc' | 'desc'
  onSort: (column: string) => void
}) {
  const active = sort === column
  return (
    <button className={cn('sort-button', active && 'sort-active')} onClick={() => onSort(column)}>
      {label}
      <ChevronDownIcon size={12} className={cn('sort-caret', active && order === 'asc' && 'sort-caret-asc')} />
    </button>
  )
}

function ResetPasswordModal({
  target,
  pending,
  onClose,
  onSubmit,
}: {
  target: User | null
  pending: boolean
  onClose: () => void
  onSubmit: (password: string) => Promise<void>
}) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    setPassword('')
    setError(null)
  }, [target])

  const generate = () => {
    const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'
    const bytes = new Uint32Array(16)
    crypto.getRandomValues(bytes)
    setPassword(Array.from(bytes, (value) => alphabet[value % alphabet.length]).join(''))
    setError(null)
  }

  const submit = async () => {
    if (password.length < 8) {
      setError('Use at least 8 characters.')
      return
    }
    try {
      await onSubmit(password)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Could not update the password.')
    }
  }

  return (
    <Modal
      open={Boolean(target)}
      onClose={onClose}
      title="Set a new password"
      description={target ? `@${target.username}` : undefined}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" loading={pending} onClick={submit}>
            Update password
          </Button>
        </>
      }
    >
      <Field label="New password" htmlFor="reset-password" hint="At least 8 characters." error={error ?? undefined}>
        <div className="input-with-action">
          <Input
            id="reset-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            placeholder="••••••••"
            autoComplete="new-password"
            invalid={Boolean(error)}
          />
          <Button size="sm" variant="secondary" onClick={generate} type="button">
            Generate
          </Button>
        </div>
      </Field>
    </Modal>
  )
}
