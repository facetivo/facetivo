import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter, RouterProvider } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from './App'
import { dashboardDrafts } from './state/dashboardDraft'
import { I18nProvider } from '@console/i18n'
import { workbenchApi } from '@console/lib/api'
import { AuthProvider } from '@console/state/auth'
import { ContentLanguageProvider } from '@console/state/contentLanguage'
import { ToastProvider } from '@console/state/toast'
import { applyTheme, storedThemeChoice, ThemeProvider } from '@console/state/theme'
import '@console/styles.css'
import './design/foundation.css'
import './app.css'
import './content.css'
import './pages/shell/shell.css'

// Before the first paint, not in an effect: an effect would show one frame of the wrong theme.
applyTheme(storedThemeChoice())

const router = createBrowserRouter([{ path: '*', element: <App /> }])

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: 0, refetchOnWindowFocus: false } },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <I18nProvider>
        <ThemeProvider>
          <ToastProvider>
            <AuthProvider api={workbenchApi} onIdentityChange={dashboardDrafts.setReader}>
              <ContentLanguageProvider load={workbenchApi.contentLanguage}>
                <RouterProvider router={router} />
              </ContentLanguageProvider>
            </AuthProvider>
          </ToastProvider>
        </ThemeProvider>
      </I18nProvider>
    </QueryClientProvider>
  </StrictMode>,
)
