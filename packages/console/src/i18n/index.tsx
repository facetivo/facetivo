import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { ApiError } from '../lib/api'
import { formatDate, formatDateTime, relativeTime } from '../lib/format'
import type { UserStatus } from '../types'
import { catalogs, defaultLocale, isLocale } from './locales'
import type { Locale, MessageKey, MessageParams } from './locales'

// A page that keeps a table of keys — a list of drawings, a list of comparisons — types its entries
// as `MessageKey` rather than `string`, so a key that was renamed is a compile error here.
export type { Locale, MessageKey, MessageParams }

const STORAGE_KEY = 'facetivo.locale'


// Stable API error codes → message keys. Anything unmapped falls back to the
// server text, which stays English until the API localises itself.
const errorKeys: Record<string, MessageKey> = {
  unauthorized: 'error.unauthorized',
  forbidden: 'error.forbidden',
  dataset_unavailable: 'datasets.unavailableInWorkspace',
  not_found: 'error.notFound',
  conflict: 'error.conflict',
  validation_failed: 'error.validationFailed',
  internal_error: 'error.internal',
  account_suspended: 'error.accountSuspended',
  invalid_credentials: 'error.invalidCredentials',
  no_password: 'error.noPassword',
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
  'One or more selected briefs are no longer available in this workspace.': 'handbook.selectionUnavailable',
  'The selected briefs are too long for this model. Choose fewer briefs or a larger context window.': 'handbook.selectionTooLong',
  'Add a translation in the platform default language.': 'contentLanguage.translationRequired',
  'Give the agent a name in its default language.': 'agents.defaultNameRequired',
  'The directory subject is required; it is what opens this account.': 'drawer.subjectRequired',
  'This identity already opens another account.': 'drawer.subjectTaken',
  'Set a password: it is how this account signs in.': 'drawer.passwordRequired',
  'Use at least 8 characters.': 'drawer.passwordTooShort',
  'Keep the password under 72 bytes.': 'validation.passwordBytes',
  'Enter a valid email address.': 'drawer.emailInvalid',
  'Enter a valid RE2 regular expression.': 'validation.re2',
  'That is not your current password.': 'password.currentWrong',
  'This deployment signs in with passwords; a directory subject is not used.':
    'drawer.subjectNotUsed',
  'This deployment signs in through an issuer; a password is not used.':
    'drawer.passwordNotUsed',
  'This username is taken.': 'drawer.usernameTaken',
  'This email is already registered.': 'drawer.emailTaken',
  'Enter a name between 1 and 80 characters.': 'drawer.nameLength',
  'A group with this name already exists.': 'groups.nameTaken',
  'This account no longer exists.': 'groups.memberGone',
  'Select a data domain to query multiple datasets.': 'datasets.askDomainRequired',
  'All datasets in a query must belong to the same data domain.': 'datasets.domainMismatch',
  'All datasets in a query must belong to the selected data domain.': 'datasets.selectedDomainMismatch',
  'A standalone dataset cannot be combined with another dataset.': 'datasets.standaloneCannotCombine',
  'Every grant needs a valid person or group.': 'datasets.domainAccessInvalidGrant',
  'One or more selected datasets are unavailable to this group.': 'spaces.dataAdmissionInvalidDatasets',
  'One or more selected domains are unavailable to this group.': 'spaces.dataAdmissionInvalidDomains',
}

function storedLocale(): Locale {
  try {
    const value = localStorage.getItem(STORAGE_KEY)
    if (isLocale(value)) return value
  } catch {
    // Use the default when storage is unavailable.
  }
  return defaultLocale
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
  permLabel: (key: string, fallback: string) => string
  permDescription: (key: string, fallback: string) => string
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
    (key: MessageKey, params?: MessageParams) =>
      interpolate(catalogs[locale].messages[key], params),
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

  const statusLabel = useCallback((status: UserStatus) => t(`status.${status}` as MessageKey), [t])

  // Capability keys are `resource:action`; the catalog spells them
  // `perm.resource.action`. Deriving the id here means a new capability only
  // needs its two catalog entries, not a registration in a third place.
  const permLabel = useCallback(
    (key: string, fallback: string) => {
      const id = `perm.${key.replace(':', '.')}` as MessageKey
      return catalogs[locale].messages[id] ?? fallback
    },
    [locale],
  )

  const permDescription = useCallback(
    (key: string, fallback: string) => {
      const id = `perm.${key.replace(':', '.')}.desc` as MessageKey
      return catalogs[locale].messages[id] ?? fallback
    },
    [locale],
  )

  const errorText = useCallback(
    (error: unknown) => {
      if (!(error instanceof ApiError)) {
        return t(error instanceof TypeError ? 'error.unreachable' : 'error.internal')
      }
      const key = errorKeys[error.code]
      if (error.code === 'validation_failed') {
        const message = Object.values(error.fields).find(Boolean)
        if (message) {
          const fieldKey = fieldKeys[message]
          return fieldKey ? t(fieldKey) : message
        }
      }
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
      permLabel,
      permDescription,
      statusLabel,
      errorText,
      fieldText,
    }),
    [
      locale,
      t,
      date,
      dateTime,
      relative,
      permLabel,
      permDescription,
      statusLabel,
      errorText,
      fieldText,
    ],
  )

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18n {
  const context = useContext(I18nContext)
  if (!context) throw new Error('useI18n must be used inside I18nProvider')
  return context
}
