import { createContext, useContext, useMemo } from 'react'
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { RoleInfo, RoleTranslation } from '@console/types'

export function roleTranslation(translations: Record<string, RoleTranslation>, field: keyof RoleTranslation, locale: string, defaultLocale = 'en'): string | undefined {
  const languages = [locale, locale.split('-')[0], defaultLocale, 'en', ...Object.keys(translations).sort()]
  return languages.map((language) => translations[language]?.[field].trim()).find(Boolean)
}

export function roleText(role: RoleInfo | undefined, field: keyof RoleTranslation, locale: string): string {
  return roleTranslation(role?.translations ?? {}, field, locale, role?.defaultLocale) ?? role?.[field] ?? ''
}

interface RolesContextValue {
  roles: RoleInfo[]
  isPending: boolean
  error: Error | null
  retry: () => void
  name: (key: string) => string
  description: (key: string) => string
}

const RolesContext = createContext<RolesContextValue | null>(null)

/**
 * Roles are data: the server returns every translation, and this picks the
 * active one. A component that only holds a role key can still render its name
 * without its own request, because the list is already cached here.
 */
export function RolesProvider({ children }: { children: ReactNode }) {
  const { locale } = useI18n()
  const { user } = useAuth()

  const { data, isPending, error, refetch } = useQuery({
    queryKey: ['roles'],
    queryFn: api.roles,
    enabled: Boolean(user),
    staleTime: 300_000,
  })

  const value = useMemo<RolesContextValue>(() => {
    const roles = data?.items ?? []
    const pick = (key: string) => roles.find((role) => role.key === key)
    return {
      roles,
      isPending,
      error,
      retry: () => { void refetch() },
      name: (key) => roleText(pick(key), 'name', locale) || key,
      description: (key) => roleText(pick(key), 'description', locale),
    }
  }, [data, error, isPending, refetch, locale])

  return <RolesContext.Provider value={value}>{children}</RolesContext.Provider>
}

export function useRoles(): RolesContextValue {
  const context = useContext(RolesContext)
  if (!context) throw new Error('useRoles must be used inside RolesProvider')
  return context
}
