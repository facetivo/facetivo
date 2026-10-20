import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'

export type ThemeChoice = 'light' | 'dark'

const STORAGE_KEY = 'facetivo.theme'

const isChoice = (value: string | null): value is ThemeChoice =>
  value === 'light' || value === 'dark'

// Two choices, not three: "follow the system" is not a mode the reader picks here, it is how
// the first visit is decided. After that the choice is theirs.
export function storedThemeChoice(): ThemeChoice {
  try {
    const stored = localStorage.getItem(STORAGE_KEY)
    if (isChoice(stored)) return stored
  } catch {
    // Storage refused: fall through to the system's preference for this session.
  }
  return prefersDark() ? 'dark' : 'light'
}

const prefersDark = () =>
  typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches

// The attribute goes on <html>, not on a subtree: the menus, popovers and pickers in this app
// are portalled to <body>, so a theme scoped to a container would leave them in the old one.
export function applyTheme(choice: ThemeChoice): void {
  document.documentElement.dataset.theme = choice
}

interface ThemeContextValue {
  choice: ThemeChoice
  setChoice: (choice: ThemeChoice) => void
}

const ThemeContext = createContext<ThemeContextValue | null>(null)

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [choice, setChoiceState] = useState<ThemeChoice>(storedThemeChoice)

  const setChoice = useCallback((next: ThemeChoice) => {
    setChoiceState(next)
    try {
      localStorage.setItem(STORAGE_KEY, next)
    } catch {
      // A browser that refuses storage still gets the switch for this session.
    }
    applyTheme(next)
  }, [])

  useEffect(() => {
    applyTheme(choice)
  }, [choice])

  const value = useMemo(() => ({ choice, setChoice }), [choice, setChoice])
  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme(): ThemeContextValue {
  const context = useContext(ThemeContext)
  if (!context) throw new Error('useTheme must be used inside ThemeProvider')
  return context
}
