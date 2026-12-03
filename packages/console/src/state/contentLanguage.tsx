import { createContext, useContext, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { isLocale, type Locale } from '@console/i18n/locales'
import type { ContentLanguageSetting } from '@console/types'
import { useAuth } from './auth'

export const contentLanguageKey = ['content-language']

const ContentLanguageContext = createContext<Locale | undefined>(undefined)

export function ContentLanguageProvider({ load, children }: {
  load: () => Promise<ContentLanguageSetting>
  children: ReactNode
}) {
  const { user, config } = useAuth()
  const { data } = useQuery({
    queryKey: contentLanguageKey,
    queryFn: load,
    enabled: Boolean(user) && !(user?.mustChangePassword && config?.mode === 'standalone'),
    refetchOnWindowFocus: 'always',
    staleTime: 15_000,
  })
  return <ContentLanguageContext.Provider value={isLocale(data?.locale) ? data.locale : undefined}>
    {children}
  </ContentLanguageContext.Provider>
}

export function useContentLanguage() {
  return useContext(ContentLanguageContext)
}
