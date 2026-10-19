import type {
  CreateGroupPayload,
  CreateUserPayload,
  Group,
  GroupListQuery,
  HealthInfo,
  Overview,
  Paginated,
  RoleInfo,
  UpdateGroupPayload,
  UpdateUserPayload,
  User,
  UserListQuery,
} from '../types'

interface ErrorEnvelope {
  code: string
  message: string
  fields?: Record<string, string>
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string>

  constructor(status: number, payload: ErrorEnvelope) {
    super(payload.message)
    this.name = 'ApiError'
    this.status = status
    this.code = payload.code
    this.fields = payload.fields ?? {}
  }
}

function toQuery(params: Record<string, unknown>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue
    search.set(key, String(value))
  }
  const encoded = search.toString()
  return encoded ? `?${encoded}` : ''
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  const response = await fetch(`/api${path}`, {
    ...init,
    headers,
    credentials: 'include',
  })

  if (response.status === 204) {
    return undefined as T
  }

  const raw = await response.text()
  let payload: unknown = null
  try {
    payload = raw ? JSON.parse(raw) : null
  } catch {
    payload = null
  }

  if (!response.ok) {
    const envelope = (payload as { error?: ErrorEnvelope } | null)?.error
    throw new ApiError(response.status, {
      code: envelope?.code ?? 'unknown_error',
      message: envelope?.message ?? `Request failed with status ${response.status}.`,
      fields: envelope?.fields,
    })
  }

  return payload as T
}

export const api = {
  login: (identifier: string, password: string) =>
    request<{ user: User; token: string; expiresAt: string }>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ identifier, password }),
    }),

  logout: () => request<void>('/auth/logout', { method: 'POST' }),

  me: () => request<{ user: User }>('/auth/me'),

  health: () => request<HealthInfo>('/health'),

  overview: () => request<Overview>('/overview'),

  roles: () => request<{ items: RoleInfo[] }>('/roles'),

  listUsers: (query: UserListQuery) =>
    request<Paginated<User>>(`/users${toQuery({ ...query })}`),

  getUser: (id: string) => request<{ user: User }>(`/users/${id}`),

  createUser: (payload: CreateUserPayload) =>
    request<{ user: User }>('/users', { method: 'POST', body: JSON.stringify(payload) }),

  updateUser: (id: string, payload: UpdateUserPayload) =>
    request<{ user: User }>(`/users/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),

  deleteUser: (id: string, version: number) =>
    request<void>(`/users/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  resetPassword: (id: string, password: string) =>
    request<void>(`/users/${id}/password`, {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),

  listGroups: (query: GroupListQuery) =>
    request<Paginated<Group>>(`/groups${toQuery({ ...query })}`),

  createGroup: (payload: CreateGroupPayload) =>
    request<{ group: Group }>('/groups', { method: 'POST', body: JSON.stringify(payload) }),

  updateGroup: (id: string, payload: UpdateGroupPayload) =>
    request<{ group: Group }>(`/groups/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),

  deleteGroup: (id: string, version: number) =>
    request<void>(`/groups/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  groupMembers: (id: string) => request<{ items: User[] }>(`/groups/${id}/members`),

  addGroupMember: (id: string, userId: string) =>
    request<void>(`/groups/${id}/members`, {
      method: 'POST',
      body: JSON.stringify({ userId }),
    }),

  removeGroupMember: (id: string, userId: string) =>
    request<void>(`/groups/${id}/members/${userId}`, { method: 'DELETE' }),
}
