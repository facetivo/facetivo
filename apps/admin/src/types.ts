export type RoleKey = 'owner' | 'admin' | 'member'
export type UserStatus = 'active' | 'invited' | 'suspended'

export interface User {
  id: string
  username: string
  email: string
  name: string
  role: RoleKey
  status: UserStatus
  lastLoginAt: string | null
  createdAt: string
  updatedAt: string
  version: number
}

export interface RoleInfo {
  key: RoleKey
  name: string
  description: string
  rank: number
  builtin: boolean
  memberCount: number
}

export interface Overview {
  totalUsers: number
  activeUsers: number
  invitedUsers: number
  suspendedUsers: number
  newUsers7d: number
  signedIn7d: number
  neverSignedIn: number
  groupCount: number
  roleBreakdown: RoleInfo[]
  recentUsers: User[]
}

export interface Group {
  id: string
  name: string
  description: string
  memberCount: number
  createdAt: string
  updatedAt: string
  version: number
}

export interface GroupListQuery {
  q?: string
  page?: number
  pageSize?: number
}

export interface CreateGroupPayload {
  name: string
  description?: string
}

export interface UpdateGroupPayload {
  name?: string
  description?: string
  expectedVersion: number
}

export interface Paginated<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
}

export interface UserListQuery {
  q?: string
  role?: string
  status?: string
  page?: number
  pageSize?: number
  sort?: string
  order?: 'asc' | 'desc'
}

export interface CreateUserPayload {
  username: string
  email?: string
  name: string
  password: string
  role: RoleKey
  status: UserStatus
}

export interface UpdateUserPayload {
  username?: string
  email?: string
  name?: string
  role?: RoleKey
  status?: UserStatus
  expectedVersion: number
}

export interface HealthInfo {
  status: string
  version: string
  env: string
  time: string
  uptimeSeconds: number
}
