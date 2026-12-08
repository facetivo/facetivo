import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from './App'
import { I18nProvider } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import { AuthProvider } from '@console/state/auth'
import { ContentLanguageProvider } from '@console/state/contentLanguage'
import { RolesProvider } from './state/roles'
import { ToastProvider } from '@console/state/toast'
import '@console/styles.css'
import './admin.css'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      staleTime: 10_000,
      refetchOnWindowFocus: false,
    },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <I18nProvider>
          <ToastProvider>
            <AuthProvider api={adminApi}>
              <ContentLanguageProvider load={adminApi.contentLanguage}>
                <RolesProvider>
                  <App />
                </RolesProvider>
              </ContentLanguageProvider>
            </AuthProvider>
          </ToastProvider>
        </I18nProvider>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
