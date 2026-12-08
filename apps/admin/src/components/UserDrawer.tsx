import { useState } from 'react'
import type { SyntheticEvent } from 'react'
import { useI18n } from '@console/i18n'
import { ApiError } from '@console/lib/api'
import { passwordProblem, validateFields } from '@console/lib/validation'
import { useAuth } from '@console/state/auth'
import { AlertIcon, TrashIcon } from '@console/components/icons'
import { Avatar, Button, Drawer, Field, Input, Select, StatusBadge } from '@console/components/ui'
import { useDraftDismissal } from './useDraftDismissal'
import type {
  CreateUserPayload,
  RoleInfo,
  RoleKey,
  UpdateUserPayload,
  User,
  UserStatus,
} from '@console/types'

interface UserDrawerProps {
  mode: 'create' | 'edit'
  user?: User
  roles: RoleInfo[]
  actorRole: RoleKey
  actorId: string
  onClose: () => void
  onCreate: (payload: CreateUserPayload) => Promise<void>
  onUpdate: (id: string, payload: UpdateUserPayload) => Promise<void>
  onDelete: (user: User) => void
}

const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const handlePattern = /^[a-z0-9][a-z0-9._-]{2,31}$/

export function UserDrawer({
  mode,
  user: currentUser,
  roles,
  actorRole,
  actorId,
  onClose,
  onCreate,
  onUpdate,
  onDelete,
}: UserDrawerProps) {
  const { t, date, dateTime, errorText, fieldText } = useI18n()
  // Which way in this deployment uses decides which field this form has: a first
  // password here, a directory subject there. A drawer that showed both would be
  // asking the operator to guess.
  const { config } = useAuth()
  const standalone = config?.mode === 'standalone'
  const [user] = useState(currentUser)
  const [name, setName] = useState(user?.name ?? '')
  const [username, setUsername] = useState(user?.username ?? '')
  const [email, setEmail] = useState(user?.email ?? '')
  const [subject, setSubject] = useState(user?.subject ?? '')
  const [password, setPassword] = useState('')
  const [pickedRole, setRole] = useState<RoleKey | undefined>(user?.role)
  const initialRole = user?.role ?? roles.find((item) => item.isDefault)?.key ?? 'member'
  const role = pickedRole ?? initialRole
  const [status, setStatus] = useState<UserStatus>(user?.status ?? 'active')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const dirty = name !== (user?.name ?? '') || username !== (user?.username ?? '') || email !== (user?.email ?? '') ||
    subject !== (user?.subject ?? '') || Boolean(password) || role !== initialRole || status !== (user?.status ?? 'active')
  const dismissal = useDraftDismissal(dirty, saving, onClose)

  const canGrantOwner = actorRole === 'owner'
  const isSelf = mode === 'edit' && user?.id === actorId
  const handle = username.trim().toLowerCase()
  const passwordIssue = password ? passwordProblem(password) : undefined

  const submit = async (event: SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!validateFields(event.currentTarget)) return

    setFields({})
    setError(null)
    setSaving(true)
    try {
      if (mode === 'create') {
        await onCreate({
          name: name.trim(),
          username: handle,
          email: email.trim(),
          ...(standalone ? { password } : { subject: subject.trim() }),
          role,
          status,
        })
      } else if (user) {
        const payload: UpdateUserPayload = { expectedVersion: user.version }
        if (name.trim() !== user.name) payload.name = name.trim()
        if (handle !== user.username) payload.username = handle
        if (email.trim() !== user.email) payload.email = email.trim()
        // A subject is only editable where a subject is how people get in.
        if (!standalone && subject.trim() !== user.subject) payload.subject = subject.trim()
        if (role !== user.role) payload.role = role
        if (status !== user.status) payload.status = status
        if (Object.keys(payload).length > 1) await onUpdate(user.id, payload)
        else onClose()
      }
    } catch (err) {
      if (err instanceof ApiError) {
        setError(errorText(err))
        setFields(fieldText(err))
      } else {
        setError(t('drawer.genericError'))
      }
    } finally {
      setSaving(false)
    }
  }

  return (<>
    <Drawer
      open
      busy={saving}
      onClose={dismissal.requestClose}
      title={mode === 'create' ? t('drawer.newTitle') : t('drawer.editTitle')}
      description={
        mode === 'create' ? t('drawer.newDescription') : `@${user?.username}`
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
              {t('common.delete')}
            </Button>
          ) : (
            <span />
          )}
          <div className="footer-actions">
            <Button variant="ghost" onClick={dismissal.requestClose} disabled={saving}>
              {t('common.cancel')}
            </Button>
            <Button variant="primary" type="submit" form="user-form" loading={saving}>
              {mode === 'create' ? t('drawer.create') : t('common.saveChanges')}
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
              <span className="cell-muted">{t('drawer.joined', { date: date(user.createdAt) })}</span>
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
          <p className="form-section-title">{t('drawer.profile')}</p>
          <Field label={t('drawer.fullName')} htmlFor="user-name" error={fields.name}
            validation={Array.from(name.trim()).length > 80 ? t('validation.maxLength', { count: 80 }) : undefined}>
            <Input
              id="user-name"
              required
              value={name}
              placeholder="Ada Lovelace"
              invalid={Boolean(fields.name)}
              onChange={(event) => setName(event.target.value)}
              autoComplete="off"
            />
          </Field>
          <Field
            label={t('drawer.username')}
            htmlFor="user-username"
            help={t('drawer.usernameHint')}
            error={fields.username}
            validation={handle && !handlePattern.test(handle) ? t('drawer.usernameInvalid') : undefined}
          >
            <Input
              id="user-username"
              required
              value={username}
              placeholder="ada.lovelace"
              invalid={Boolean(fields.username)}
              onChange={(event) => setUsername(event.target.value)}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
            />
          </Field>
          <Field label={t('drawer.email')} htmlFor="user-email" error={fields.email}
            validation={email.trim() && !emailPattern.test(email.trim()) ? t('drawer.emailInvalid') : undefined}>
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
          {standalone ? (
            mode === 'create' ? (
              <>
                <Field
                  label={t('drawer.password')}
                  htmlFor="user-password"
                  help={t('drawer.passwordHint')}
                  error={fields.password}
                  validation={passwordIssue ? t(passwordIssue) : undefined}
                >
                  <Input
                    id="user-password"
                    type="password"
                    required
                    value={password}
                    invalid={Boolean(fields.password)}
                    onChange={(event) => setPassword(event.target.value)}
                    autoComplete="new-password"
                  />
                </Field>
                <p className="field-hint">{t('users.firstPasswordNotice')}</p>
              </>
            ) : (
              // Replacing somebody else's secret is a menu action on the row, so
              // this form only says whether there is one to replace.
              <p className="field-hint">
                {user?.hasPassword ? t('drawer.passwordSet') : t('drawer.passwordMissing')}
              </p>
            )
          ) : (
            <Field
              label={t('drawer.subject')}
              htmlFor="user-subject"
              help={t('drawer.subjectHint')}
              error={fields.subject}
            >
              <Input
                id="user-subject"
                required={mode === 'create'}
                value={subject}
                placeholder="00u1abcd…"
                invalid={Boolean(fields.subject)}
                onChange={(event) => setSubject(event.target.value)}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
              />
            </Field>
          )}
        </div>

        <div className="form-section">
          <p className="form-section-title">{t('drawer.access')}</p>
          <div className="form-row">
            <Field label={t('drawer.role')} htmlFor="user-role" error={fields.role}>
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
            <Field label={t('drawer.status')} htmlFor="user-status" error={fields.status}>
              <Select
                id="user-status"
                value={status}
                onChange={(event) => setStatus(event.target.value as UserStatus)}
              >
                <option value="active">{t('status.active')}</option>
                <option value="invited">{t('status.invited')}</option>
                <option value="suspended">{t('status.suspended')}</option>
              </Select>
            </Field>
          </div>
          <p className="field-hint">
            {role === 'owner'
              ? t('drawer.roleOwnerHint')
              : role === 'admin'
                ? t('drawer.roleAdminHint')
                : t('drawer.roleMemberHint')}
          </p>
        </div>

        {mode === 'edit' && user ? (
          <div className="form-section">
            <p className="form-section-title">{t('drawer.security')}</p>
            <dl className="meta-list meta-list-compact">
              <div>
                <dt>{t('drawer.lastSignIn')}</dt>
                <dd>{dateTime(user.lastLoginAt)}</dd>
              </div>
              <div>
                <dt>{t('users.colCreated')}</dt>
                <dd>{dateTime(user.createdAt)}</dd>
              </div>
              <div>
                <dt>{t('drawer.recordVersion')}</dt>
                <dd>v{user.version}</dd>
              </div>
            </dl>
          </div>
        ) : null}
      </form>
    </Drawer>
    {dismissal.confirmation}
  </>)
}
