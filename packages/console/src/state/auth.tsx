import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from '../lib/api'
import type { AuthConfig, User } from '../types'

interface AuthContextValue {
  user: User | null
  ready: boolean
  // Which door this deployment has. Null until the first answer arrives — and null afterwards too
  // when the request failed, because a door this page guessed is a door that sends people to the
  // wrong place.
  config: AuthConfig | null
  // Whether that answer never came. A page that draws a sign-in it cannot perform is worse than one
  // that says the API is unreachable.
  configFailed: boolean
  login: (identifier: string, password: string) => Promise<void>
  logout: () => Promise<void>
  refresh: () => Promise<void>
  applyUser: (user: User) => void
  can: (permission: string) => boolean
}

const AuthContext = createContext<AuthContextValue | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [config, setConfig] = useState<AuthConfig | null>(null)
  const [configFailed, setConfigFailed] = useState(false)
  const [ready, setReady] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const session = await api.me()
      setUser(session.user)
    } catch {
      setUser(null)
    }
  }, [])

  useEffect(() => {
    let active = true
    api
      .authConfig()
      .then((next) => {
        if (active) setConfig(next)
      })
      .catch(() => {
        if (active) setConfigFailed(true)
      })
    api
      .me()
      .then((session) => {
        if (active) setUser(session.user)
      })
      .catch(() => {
        if (active) setUser(null)
      })
      .finally(() => {
        if (active) setReady(true)
      })
    return () => {
      active = false
    }
  }, [])

  // The standalone door: the API sets the session cookie on the way out, so
  // nothing is kept on this side and nothing is readable by a script here.
  const login = useCallback(async (identifier: string, password: string) => {
    const session = await api.login(identifier, password)
    setUser(session.user)
  }, [])

  const logout = useCallback(async () => {
    // A standalone process owns the session it set, so it is the one that clears
    // it. An external one only reads the cookie its front door wrote, and
    // clearing it here would be a lie: going to the door is the only thing that
    // ends that session.
    if (config?.mode === 'standalone') {
      try {
        await api.logout()
      } finally {
        setUser(null)
      }
      return
    }
    setUser(null)
    if (config?.logoutUrl) window.location.assign(config.logoutUrl)
  }, [config])

  const applyUser = useCallback((next: User) => setUser(next), [])

  // The console enables an action only when the API says the account has it.
  // Nothing infers permission from a role key or a rank.
  const can = useCallback(
    (permission: string) => user?.permissions?.includes(permission) ?? false,
    [user],
  )

  const value = useMemo(
    () => ({ user, ready, config, configFailed, login, logout, refresh, applyUser, can }),
    [user, ready, config, configFailed, login, logout, refresh, applyUser, can],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext)
  if (!context) throw new Error('useAuth must be used inside AuthProvider')
  return context
}
