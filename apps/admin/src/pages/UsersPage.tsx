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
  Select,
  StatusBadge,
  TableSkeleton,
  cn,
} from '@console/components/ui'
import { RoleBadge } from '../components/RoleBadge'
import { ChevronDownIcon, KeyIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { CreateUserPayload, UpdateUserPayload, User } from '@console/types'

const PAGE_SIZE = 20

export function UsersPage() {
  const { user: actor, applyUser, can, config } = useAuth()
  const { push } = useToast()
  const { t, date, relative, errorText } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const routeUserId = useParams().userId
  // A password can only be handed out where a password is how people get in.
  const standalone = config?.mode === 'standalone'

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
  const [newPassword, setNewPassword] = useState('')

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
      push('success', t('users.createdToast'), `@${result.user.username}`)
      invalidate()
      closeDrawer()
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpdateUserPayload }) =>
      api.updateUser(id, payload),
    onSuccess: (result) => {
      push('success', t('users.savedToast'), `@${result.user.username}`)
      if (actor && result.user.id === actor.id) applyUser(result.user)
      invalidate()
      closeDrawer()
    },
    onError: (error, variables) => {
      if (error instanceof ApiError && error.status === 409) {
        push('error', t('users.conflictToast'), t('users.conflictDescription'))
        queryClient.invalidateQueries({ queryKey: ['user', variables.id] })
        invalidate()
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (target: User) => api.deleteUser(target.id, target.version),
    onSuccess: () => {
      push('success', t('users.deletedToast'), t('users.deletedDescription'))
      setDeleteTarget(null)
      if (editing) closeDrawer()
      invalidate()
    },
    onError: (error) => {
      push('error', t('users.deleteFailed'), errorText(error))
    },
  })

  const resetMutation = useMutation({
    mutationFn: ({ id, password }: { id: string; password: string }) =>
      api.resetPassword(id, password),
    onSuccess: () => {
      push('success', t('users.passwordResetToast'), t('users.passwordResetDescription'))
      setResetTarget(null)
      setNewPassword('')
      invalidate()
    },
    onError: (error) => {
      push('error', t('users.passwordResetFailed'), errorText(error))
    },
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
                placeholder={t('users.searchPlaceholder')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label={t('users.searchLabel')}
              />
            </div>

            <div className="segmented" role="group" aria-label={t('users.filterByRole')}>
              <button
                type="button"
                aria-pressed={roleFilter === 'all'}
                onClick={() => {
                  setRoleFilter('all')
                  setPage(1)
                }}
              >
                {t('common.all')}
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
              aria-label={t('users.filterByStatus')}
              value={statusFilter}
              onChange={(event) => {
                setStatusFilter(event.target.value)
                setPage(1)
              }}
            >
              <option value="all">{t('users.allStatuses')}</option>
              <option value="active">{t('status.active')}</option>
              <option value="invited">{t('status.invited')}</option>
              <option value="suspended">{t('status.suspended')}</option>
            </Select>

            {filtersActive ? (
              <button className="link-quiet" onClick={clearFilters}>
                {t('common.clear')}
              </button>
            ) : null}
          </div>

          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              disabled={!can('platform:users:create')}
              onClick={() => setCreating(true)}
            >
              {t('users.add')}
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
                      label={t('users.colUser')}
                      column="name"
                      sort={sort}
                      order={order}
                      onSort={toggleSort}
                    />
                  </th>
                  <th>
                    <SortButton
                      label={t('users.colUsername')}
                      column="username"
                      sort={sort}
                      order={order}
                      onSort={toggleSort}
                    />
                  </th>
                  <th>{t('users.colEmail')}</th>
                  <th>{t('users.colRole')}</th>
                  <th>{t('users.colStatus')}</th>
                  <th>
                    <SortButton
                      label={t('users.colLastSignIn')}
                      column="last_login_at"
                      sort={sort}
                      order={order}
                      onSort={toggleSort}
                    />
                  </th>
                  <th>
                    <SortButton
                      label={t('users.colCreated')}
                      column="created_at"
                      sort={sort}
                      order={order}
                      onSort={toggleSort}
                    />
                  </th>
                  <th aria-label={t('common.actions')} />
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
                        title={
                          filtersActive ? t('users.emptyFilteredTitle') : t('users.emptyTitle')
                        }
                        description={
                          filtersActive
                            ? t('users.emptyFilteredDescription')
                            : t('users.emptyDescription')
                        }
                        action={
                          filtersActive ? (
                            <button className="link-quiet" onClick={clearFilters}>
                              {t('common.clearFilters')}
                            </button>
                          ) : (
                            <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
                              {t('users.add')}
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
                            {isSelf ? <span className="self-chip">{t('users.you')}</span> : null}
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
                        <td className="cell-muted">{relative(row.lastLoginAt)}</td>
                        <td className="cell-muted">{date(row.createdAt)}</td>
                        <td className="cell-actions" onClick={(event) => event.stopPropagation()}>
                          <Menu
                            label={t('users.actionsFor', { name: row.name })}
                            items={[
                              {
                                label: t('users.editAccount'),
                                onSelect: () => navigate(`/users/${row.id}`),
                              },
                              ...(standalone
                                ? [
                                    {
                                      label: t('users.resetPassword'),
                                      icon: <KeyIcon size={14} />,
                                      onSelect: () => {
                                        setNewPassword('')
                                        setResetTarget(row)
                                      },
                                    },
                                  ]
                                : []),
                              {
                                label: t('users.deleteAccount'),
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
      />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title={t('users.deleteTitle')}
        description={deleteTarget ? `@${deleteTarget.username}` : undefined}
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
              {t('users.deleteAccount')}
            </Button>
          </>
        }
      >
        <p className="modal-copy">
          {t('users.deleteBody', { name: deleteTarget?.name ?? '' })}
        </p>
      </Modal>

      <Modal
        open={Boolean(resetTarget)}
        onClose={() => setResetTarget(null)}
        title={t('users.resetPasswordTitle')}
        description={resetTarget ? `@${resetTarget.username}` : undefined}
        footer={
          <>
            <Button variant="ghost" onClick={() => setResetTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              loading={resetMutation.isPending}
              disabled={newPassword.length < 8}
              onClick={() =>
                resetTarget && resetMutation.mutate({ id: resetTarget.id, password: newPassword })
              }
            >
              {t('users.resetPassword')}
            </Button>
          </>
        }
      >
        {/* The operator reads this out or sends it on; it never comes back from the
            API, so the box is the only copy. */}
        <Field label={t('drawer.password')} htmlFor="reset-password" hint={t('drawer.passwordHint')}>
          <Input
            id="reset-password"
            type="password"
            autoComplete="new-password"
            value={newPassword}
            onChange={(event) => setNewPassword(event.target.value)}
          />
        </Field>
        <p className="field-hint">{t('users.firstPasswordNotice')}</p>
      </Modal>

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
