import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { resetReaderCache, type AuthAPI } from '../lib/api'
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
  retryConfig: () => void
  login: (identifier: string, password: string) => Promise<void>
  logout: () => Promise<void>
  refresh: () => Promise<void>
  applyUser: (user: User) => void
  can: (permission: string) => boolean
}

const AuthContext = createContext<AuthContextValue | null>(null)

export function AuthProvider({ api, children, onIdentityChange }: {
  api: AuthAPI
  children: ReactNode
  onIdentityChange?: (id: string) => void
}) {
  const [user, setUser] = useState<User | null>(null)
  const [config, setConfig] = useState<AuthConfig | null>(null)
  const [configFailed, setConfigFailed] = useState(false)
  const [configAttempt, setConfigAttempt] = useState(0)
  const [ready, setReady] = useState(false)
  const client = useQueryClient()
  const identity = useRef<string | null>(null)
  const adopt = useCallback((next: User | null) => {
    if (identity.current !== (next?.id ?? null)) {
      void client.cancelQueries()
      client.clear()
      resetReaderCache()
      identity.current = next?.id ?? null
      onIdentityChange?.(next?.id ?? '')
    }
    setUser(next)
  }, [client, onIdentityChange])

  const refresh = useCallback(async () => {
    try {
      const session = await api.me()
      adopt(session.user)
    } catch {
      adopt(null)
    }
  }, [api, adopt])

  const retryConfig = useCallback(() => {
    setConfigFailed(false)
    setConfigAttempt((attempt) => attempt + 1)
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
    return () => {
      active = false
    }
  }, [api, configAttempt])

  useEffect(() => {
    let active = true
    api
      .me()
      .then((session) => {
        if (active) adopt(session.user)
      })
      .catch(() => {
        if (active) adopt(null)
      })
      .finally(() => {
        if (active) setReady(true)
      })
    return () => {
      active = false
    }
  }, [api, adopt])

  // The standalone door: the API sets the session cookie on the way out, so
  // nothing is kept on this side and nothing is readable by a script here.
  const login = useCallback(async (identifier: string, password: string) => {
    const session = await api.login(identifier, password)
    adopt(session.user)
  }, [api, adopt])

  const logout = useCallback(async () => {
    // A standalone process owns the session it set, so it is the one that clears
    // it. An external one only reads the cookie its front door wrote, and
    // clearing it here would be a lie: going to the door is the only thing that
    // ends that session.
    if (config?.mode === 'standalone') {
      await api.logout()
      adopt(null)
      return
    }
    adopt(null)
    if (config?.logoutUrl) window.location.assign(config.logoutUrl)
  }, [api, config, adopt])

  const applyUser = useCallback((next: User) => adopt(next), [adopt])

  // The console enables an action only when the API says the account has it.
  // Nothing infers permission from a role key or a rank.
  const can = useCallback(
    (permission: string) => user?.permissions?.includes(permission) ?? false,
    [user],
  )

  const value = useMemo(
    () => ({ user, ready, config, configFailed, retryConfig, login, logout, refresh, applyUser, can }),
    [user, ready, config, configFailed, retryConfig, login, logout, refresh, applyUser, can],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext)
  if (!context) throw new Error('useAuth must be used inside AuthProvider')
  return context
}
