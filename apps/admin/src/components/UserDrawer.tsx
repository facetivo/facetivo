import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { ApiError } from '../lib/api'
import { formatDate, formatDateTime } from '../lib/format'
import { AlertIcon, KeyIcon, TrashIcon } from './icons'
import { Avatar, Button, Drawer, Field, Input, Select, StatusBadge } from './ui'
import type { CreateUserPayload, RoleInfo, RoleKey, UpdateUserPayload, User, UserStatus } from '../types'

interface UserDrawerProps {
  open: boolean
  mode: 'create' | 'edit'
  user?: User
  roles: RoleInfo[]
  actorRole: RoleKey
  actorId: string
  onClose: () => void
  onCreate: (payload: CreateUserPayload) => Promise<void>
  onUpdate: (id: string, payload: UpdateUserPayload) => Promise<void>
  onDelete: (user: User) => void
  onResetPassword: (user: User) => void
}

const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const handlePattern = /^[a-z0-9][a-z0-9._-]{2,31}$/

export function UserDrawer({
  open,
  mode,
  user,
  roles,
  actorRole,
  actorId,
  onClose,
  onCreate,
  onUpdate,
  onDelete,
  onResetPassword,
}: UserDrawerProps) {
  const [name, setName] = useState('')
  const [username, setUsername] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [role, setRole] = useState<RoleKey>('member')
  const [status, setStatus] = useState<UserStatus>('active')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
    setName(user?.name ?? '')
    setUsername(user?.username ?? '')
    setEmail(user?.email ?? '')
    setPassword('')
    setRole(user?.role ?? 'member')
    setStatus(user?.status ?? 'active')
    setFields({})
    setError(null)
    setSaving(false)
  }, [open, user])

  const canGrantOwner = actorRole === 'owner'
  const isSelf = mode === 'edit' && user?.id === actorId

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const nextFields: Record<string, string> = {}
    if (!name.trim()) nextFields.name = 'Name is required.'
    const handle = username.trim().toLowerCase()
    if (!handle) nextFields.username = 'Username is required.'
    else if (!handlePattern.test(handle)) {
      nextFields.username = 'Use 3-32 characters: lowercase letters, digits, dot, dash or underscore.'
    }
    if (email.trim() && !emailPattern.test(email.trim())) nextFields.email = 'Enter a valid email address.'
    if (mode === 'create' && password.length < 8) nextFields.password = 'Use at least 8 characters.'
    if (Object.keys(nextFields).length > 0) {
      setFields(nextFields)
      return
    }

    setFields({})
    setError(null)
    setSaving(true)
    try {
      if (mode === 'create') {
        await onCreate({
          name: name.trim(),
          username: handle,
          email: email.trim(),
          password,
          role,
          status,
        })
      } else if (user) {
        const payload: UpdateUserPayload = { expectedVersion: user.version }
        if (name.trim() !== user.name) payload.name = name.trim()
        if (handle !== user.username) payload.username = handle
        if (email.trim() !== user.email) payload.email = email.trim()
        if (role !== user.role) payload.role = role
        if (status !== user.status) payload.status = status
        if (Object.keys(payload).length > 1) await onUpdate(user.id, payload)
        else onClose()
      }
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message)
        setFields(err.fields)
      } else {
        setError('Something went wrong. Please retry.')
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={mode === 'create' ? 'New account' : 'Account details'}
      description={
        mode === 'create' ? 'Create a platform account and assign its access level.' : `@${user?.username}`
      }
      footer={
        <>
          {mode === 'edit' && user ? (
            <Button
              variant="ghost"
              className="btn-danger-text"
              icon={<TrashIcon size={15} />}
              onClick={() => onDelete(user)}
              disabled={saving || isSelf}
            >
              Delete
            </Button>
          ) : (
            <span />
          )}
          <div className="footer-actions">
            <Button variant="ghost" onClick={onClose} disabled={saving}>
              Cancel
            </Button>
            <Button variant="primary" type="submit" form="user-form" loading={saving}>
              {mode === 'create' ? 'Create account' : 'Save changes'}
            </Button>
          </div>
        </>
      }
    >
      {mode === 'edit' && user ? (
        <div className="drawer-identity">
          <Avatar name={user.name} size={40} />
          <div>
            <p className="drawer-identity-name">{user.name}</p>
            <div className="drawer-identity-meta">
              <StatusBadge status={user.status} />
              <span className="dot-sep" aria-hidden="true" />
              <span className="cell-muted">@{user.username}</span>
              <span className="dot-sep" aria-hidden="true" />
              <span className="cell-muted">Joined {formatDate(user.createdAt)}</span>
            </div>
          </div>
        </div>
      ) : null}

      {error ? (
        <div className="alert alert-error" role="alert">
          <AlertIcon size={15} />
          <span>{error}</span>
        </div>
      ) : null}

      <form id="user-form" onSubmit={submit} noValidate className="form-stack">
        <div className="form-section">
          <p className="form-section-title">Profile</p>
          <Field label="Full name" htmlFor="user-name" error={fields.name}>
            <Input
              id="user-name"
              value={name}
              placeholder="Ada Lovelace"
              invalid={Boolean(fields.name)}
              onChange={(event) => setName(event.target.value)}
              autoComplete="off"
            />
          </Field>
          <Field
            label="Username"
            htmlFor="user-username"
            hint="Used to sign in. Lowercase letters, digits, dot, dash or underscore."
            error={fields.username}
          >
            <Input
              id="user-username"
              value={username}
              placeholder="ada.lovelace"
              invalid={Boolean(fields.username)}
              onChange={(event) => setUsername(event.target.value)}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
            />
          </Field>
          <Field label="Email (optional)" htmlFor="user-email" error={fields.email}>
            <Input
              id="user-email"
              type="email"
              value={email}
              placeholder="ada@company.com"
              invalid={Boolean(fields.email)}
              onChange={(event) => setEmail(event.target.value)}
              autoComplete="off"
            />
          </Field>
          {mode === 'create' ? (
            <Field
              label="Initial password"
              htmlFor="user-password"
              hint="At least 8 characters. Share it over a secure channel."
              error={fields.password}
            >
              <Input
                id="user-password"
                type="password"
                value={password}
                placeholder="••••••••"
                invalid={Boolean(fields.password)}
                onChange={(event) => setPassword(event.target.value)}
                autoComplete="new-password"
              />
            </Field>
          ) : null}
        </div>

        <div className="form-section">
          <p className="form-section-title">Access</p>
          <div className="form-row">
            <Field label="Role" htmlFor="user-role" error={fields.role}>
              <Select
                id="user-role"
                value={role}
                onChange={(event) => setRole(event.target.value as RoleKey)}
              >
                {roles.map((item) => (
                  <option key={item.key} value={item.key} disabled={item.key === 'owner' && !canGrantOwner}>
                    {item.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Status" htmlFor="user-status" error={fields.status}>
              <Select
                id="user-status"
                value={status}
                onChange={(event) => setStatus(event.target.value as UserStatus)}
              >
                <option value="active">Active</option>
                <option value="invited">Invited</option>
                <option value="suspended">Suspended</option>
              </Select>
            </Field>
          </div>
          <p className="field-hint">
            {role === 'owner'
              ? 'Owners can change roles, manage every account, and cannot be removed by admins.'
              : role === 'admin'
                ? 'Admins manage accounts below their own role. They cannot grant owner.'
                : 'Members can sign in to the console but cannot manage accounts.'}
          </p>
        </div>

        {mode === 'edit' && user ? (
          <div className="form-section">
            <p className="form-section-title">Security</p>
            <div className="detail-row">
              <span>
                <KeyIcon size={14} /> Password
              </span>
              <Button size="sm" variant="secondary" onClick={() => onResetPassword(user)}>
                Set new password
              </Button>
            </div>
            <dl className="meta-list meta-list-compact">
              <div>
                <dt>Last sign-in</dt>
                <dd>{formatDateTime(user.lastLoginAt)}</dd>
              </div>
              <div>
                <dt>Created</dt>
                <dd>{formatDateTime(user.createdAt)}</dd>
              </div>
              <div>
                <dt>Record version</dt>
                <dd>v{user.version}</dd>
              </div>
            </dl>
          </div>
        ) : null}
      </form>
    </Drawer>
  )
}
