import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { ApiError } from '../lib/api'
import { formatDate, formatDateTime, relativeTime } from '../lib/format'
import type { UserStatus } from '../types'
import { isLocale } from './locale'
import type { Locale } from './locale'
import { en, zh } from './messages'
import type { MessageKey, MessageParams } from './messages'

const catalogs: Record<Locale, Record<MessageKey, string>> = { en, zh }
const STORAGE_KEY = 'facetivo.locale'

const roleKeys = ['owner', 'admin', 'member']

// Stable API error codes → message keys. Anything unmapped falls back to the
// server text, which stays English until the API localises itself.
const errorKeys: Record<string, MessageKey> = {
  unauthorized: 'error.unauthorized',
  forbidden: 'error.forbidden',
  not_found: 'error.notFound',
  conflict: 'error.conflict',
  validation_failed: 'error.validationFailed',
  internal_error: 'error.internal',
  invalid_credentials: 'error.invalidCredentials',
  account_suspended: 'error.accountSuspended',
  insufficient_role: 'error.insufficientRole',
  insufficient_rank: 'error.insufficientRank',
  self_role_change: 'error.selfRoleChange',
  self_delete: 'error.selfDelete',
  role_escalation: 'error.roleEscalation',
  last_owner: 'error.lastOwner',
}

// Field-level validation carries no code yet, only prose. These are the exact
// strings the services emit today; unknown ones render verbatim.
const fieldKeys: Record<string, MessageKey> = {
  'Username or email is required.': 'auth.identifierRequired',
  'Password is required.': 'auth.passwordRequired',
  'password must be at least 8 characters': 'users.passwordTooShort',
  'password must be at most 72 bytes': 'users.passwordTooLong',
  'This username is taken.': 'drawer.usernameTaken',
  'This email is already registered.': 'drawer.emailTaken',
  'Enter a name between 1 and 80 characters.': 'drawer.nameLength',
  'A group with this name already exists.': 'groups.nameTaken',
  'This account no longer exists.': 'groups.memberGone',
}

function storedLocale(): Locale {
  try {
    const value = localStorage.getItem(STORAGE_KEY)
    if (isLocale(value)) return value
  } catch {
    // Private mode: fall through to the browser preference.
  }
  return (navigator.language ?? '').toLowerCase().startsWith('zh') ? 'zh' : 'en'
}

function isRoleKey(value: string): boolean {
  return roleKeys.includes(value)
}

function interpolate(template: string, params?: MessageParams): string {
  if (!params) return template
  return template.replace(/\{(\w+)\}/g, (match, key: string) =>
    key in params ? String(params[key]) : match,
  )
}

export interface I18n {
  locale: Locale
  setLocale: (locale: Locale) => void
  t: (key: MessageKey, params?: MessageParams) => string
  date: (value: string | null) => string
  dateTime: (value: string | null) => string
  relative: (value: string | null) => string
  roleLabel: (key: string, fallback?: string) => string
  roleDescription: (key: string, fallback: string) => string
  statusLabel: (status: UserStatus) => string
  errorText: (error: unknown) => string
  fieldText: (error: unknown) => Record<string, string>
}

const I18nContext = createContext<I18n | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocale] = useState<Locale>(storedLocale)

  useEffect(() => {
    document.documentElement.lang = locale
    try {
      localStorage.setItem(STORAGE_KEY, locale)
    } catch {
      // Private mode: the in-memory choice still applies to this session.
    }
  }, [locale])

  const t = useCallback(
    (key: MessageKey, params?: MessageParams) => interpolate(catalogs[locale][key], params),
    [locale],
  )

  const date = useCallback((value: string | null) => formatDate(value, locale), [locale])
  const dateTime = useCallback((value: string | null) => formatDateTime(value, locale), [locale])

  const relative = useCallback(
    (value: string | null) => {
      if (!value) return t('time.never')
      return relativeTime(value, locale) ?? t('time.justNow')
    },
    [locale, t],
  )

  const roleLabel = useCallback(
    (key: string, fallback?: string) =>
      isRoleKey(key) ? t(`role.${key}` as MessageKey) : (fallback ?? key),
    [t],
  )

  const roleDescription = useCallback(
    (key: string, fallback: string) =>
      isRoleKey(key) ? t(`role.${key}.description` as MessageKey) : fallback,
    [t],
  )

  const statusLabel = useCallback((status: UserStatus) => t(`status.${status}` as MessageKey), [t])

  const errorText = useCallback(
    (error: unknown) => {
      if (!(error instanceof ApiError)) {
        return t(error instanceof TypeError ? 'error.unreachable' : 'error.internal')
      }
      const key = errorKeys[error.code]
      return key ? t(key) : error.message
    },
    [t],
  )

  const fieldText = useCallback(
    (error: unknown) => {
      if (!(error instanceof ApiError)) return {}
      const translated: Record<string, string> = {}
      for (const [field, message] of Object.entries(error.fields)) {
        const key = fieldKeys[message]
        translated[field] = key ? t(key) : message
      }
      return translated
    },
    [t],
  )

  const value = useMemo(
    () => ({
      locale,
      setLocale,
      t,
      date,
      dateTime,
      relative,
      roleLabel,
      roleDescription,
      statusLabel,
      errorText,
      fieldText,
    }),
    [locale, t, date, dateTime, relative, roleLabel, roleDescription, statusLabel, errorText, fieldText],
  )

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18n {
  const context = useContext(I18nContext)
  if (!context) throw new Error('useI18n must be used inside I18nProvider')
  return context
}
