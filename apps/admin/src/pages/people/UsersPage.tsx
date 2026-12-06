import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { UserDrawer } from '../../components/UserDrawer'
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
  Spinner,
  StatusBadge,
  TableSkeleton,
  cn,
} from '@console/components/ui'
import { RoleBadge } from '../../components/RoleBadge'
import { roleText } from '../../state/roles'
import { ChevronDownIcon, KeyIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, adminApi as api } from '@console/lib/api'
import { passwordProblem } from '@console/lib/validation'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { CreateUserPayload, UpdateUserPayload, User } from '@console/types'
import './users.css'

const PAGE_SIZE = 20

export function UsersPage() {
  const { user: actor, applyUser, can, config } = useAuth()
  const { push } = useToast()
  const { t, date, relative, errorText, locale } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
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

  const creating = !routeUserId && searchParams.get('new') === '1'
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null)
  const [resetTarget, setResetTarget] = useState<User | null>(null)
  const [newPassword, setNewPassword] = useState('')
  const passwordIssue = newPassword ? passwordProblem(newPassword) : undefined

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedSearch(search.trim())
      setPage(1)
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search])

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

  const editing = routeUserId ? routeUser.data?.user : undefined

  const userPath = (id: string) => `/users/${encodeURIComponent(id)}${location.search}${location.hash}`
  const openCreate = () => {
    const params = new URLSearchParams(searchParams)
    params.set('new', '1')
    navigate({ pathname: '/users', search: params.toString(), hash: location.hash })
  }
  const closeDrawer = () => {
    const params = new URLSearchParams(searchParams)
    params.delete('new')
    navigate({ pathname: '/users', search: params.toString(), hash: location.hash }, { replace: true })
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
  const sortDirection = (column: string) =>
    sort === column ? (order === 'asc' ? 'ascending' : 'descending') : undefined

  const filtersActive = roleFilter !== 'all' || statusFilter !== 'all' || search.trim() !== ''
  const clearFilters = () => {
    setSearch('')
    setDebouncedSearch('')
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
        <div className="toolbar users-toolbar">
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

            <Select aria-label={t('users.filterByRole')} value={roleFilter}
              onChange={(event) => { setRoleFilter(event.target.value); setPage(1) }}>
              <option value="all">{t('users.allRoles')}</option>
              {(rolesQuery.data?.items ?? []).map((role) => <option key={role.key} value={role.key}>
                {roleText(role, 'name', locale)}
              </option>)}
            </Select>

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
              <button type="button" className="link-quiet" onClick={clearFilters}>
                {t('common.clearFilters')}
              </button>
            ) : null}
          </div>

          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              disabled={!can('platform:users:create')}
              onClick={openCreate}
            >
              {t('users.add')}
            </Button>
          </div>
        </div>

        {routeUserId && !editing ? <div className="users-detail-feedback" role={routeUser.isError ? 'alert' : 'status'}>
          {routeUser.isError ? <>
            <span>{errorText(routeUser.error)}</span>
            <Button size="sm" onClick={() => void routeUser.refetch()}>{t('common.retry')}</Button>
            <Button size="sm" variant="ghost" onClick={closeDrawer}>{t('common.back')}</Button>
          </> : <Spinner />}
        </div> : null}
        <div className="table-card">
          {usersQuery.isPending ? (
            <div className="users-table-state"><TableSkeleton rows={6} columns={5} /></div>
          ) : usersQuery.isError ? (
            <div className="users-table-state" role="alert">
              <p className="field-error">{errorText(usersQuery.error)}</p>
              <Button size="sm" onClick={() => void usersQuery.refetch()}>{t('common.retry')}</Button>
            </div>
          ) : rows.length === 0 ? (
            <EmptyState
              title={t(filtersActive ? 'users.emptyFilteredTitle' : 'users.emptyTitle')}
              description={t(filtersActive ? 'users.emptyFilteredDescription' : 'users.emptyDescription')}
            />
          ) : (
            <div className="table-scroll" role="region" aria-label={t('nav.users')} tabIndex={0}>
              <table className="table table-users">
                <colgroup><col /><col /><col /><col /><col /><col /><col /><col /></colgroup>
                <thead>
                  <tr>
                    <th scope="col" aria-sort={sortDirection('name')}>
                      <SortButton
                        label={t('users.colUser')}
                        column="name"
                        sort={sort}
                        order={order}
                        onSort={toggleSort}
                      />
                    </th>
                    <th scope="col" aria-sort={sortDirection('username')}>
                      <SortButton
                        label={t('users.colUsername')}
                        column="username"
                        sort={sort}
                        order={order}
                        onSort={toggleSort}
                      />
                    </th>
                    <th scope="col">{t('users.colEmail')}</th>
                    <th scope="col">{t('users.colRole')}</th>
                    <th scope="col">{t('users.colStatus')}</th>
                    <th scope="col" aria-sort={sortDirection('last_login_at')}>
                      <SortButton
                        label={t('users.colLastSignIn')}
                        column="last_login_at"
                        sort={sort}
                        order={order}
                        onSort={toggleSort}
                      />
                    </th>
                    <th scope="col" aria-sort={sortDirection('created_at')}>
                      <SortButton
                        label={t('users.colCreated')}
                        column="created_at"
                        sort={sort}
                        order={order}
                        onSort={toggleSort}
                      />
                    </th>
                    <th scope="col" className="users-actions-column" aria-label={t('common.actions')} />
                  </tr>
                </thead>
                <tbody>
                  {rows.map((row) => {
                    const isSelf = row.id === actor?.id
                    return (
                      <tr
                        key={row.id}
                        className="row-clickable"
                        onClick={() => navigate(userPath(row.id))}
                      >
                        <td>
                          <Link className="cell-user users-user-link" to={userPath(row.id)} onClick={(event) => event.stopPropagation()}>
                            <Avatar name={row.name} size={26} />
                            <span className="cell-name" title={row.name}>{row.name}</span>
                            {isSelf ? <span className="self-chip">{t('users.you')}</span> : null}
                          </Link>
                        </td>
                        <td className="cell-handle" title={row.username}>@{row.username}</td>
                        <td className="cell-muted" title={row.email}>{row.email || '—'}</td>
                        <td>
                          <RoleBadge role={row.role} />
                        </td>
                        <td>
                          <StatusBadge status={row.status} />
                        </td>
                        <td className="cell-muted">{relative(row.lastLoginAt)}</td>
                        <td className="cell-muted">{date(row.createdAt)}</td>
                        <td className="cell-actions users-actions-column" onClick={(event) => event.stopPropagation()}>
                          <Menu
                            label={t('users.actionsFor', { name: row.name })}
                            items={[
                              {
                                label: t('users.editAccount'),
                                onSelect: () => navigate(userPath(row.id)),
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
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>

        {total > 0 ? (
          <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
        ) : null}
      </div>

      {creating || editing ? <UserDrawer
        key={editing?.id ?? 'new'}
        mode={creating ? 'create' : 'edit'}
        user={editing}
        roles={rolesQuery.data?.items ?? []}
        actorRole={actor?.role ?? 'member'}
        actorId={actor?.id ?? ''}
        onClose={closeDrawer}
        onCreate={handleCreate}
        onUpdate={handleUpdate}
        onDelete={setDeleteTarget}
      /> : null}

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
              disabled={!newPassword || Boolean(passwordIssue)}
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
        <Field label={t('drawer.password')} htmlFor="reset-password" help={t('drawer.passwordHint')}
          validation={passwordIssue ? t(passwordIssue) : undefined}>
          <Input
            id="reset-password"
            required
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
