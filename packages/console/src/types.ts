// Roles are rows, not a closed set: an owner can create new ones at runtime, so
// the key is a string. The three built-ins keep their well-known keys.
export type RoleKey = string
export type UserStatus = 'active' | 'invited' | 'suspended'

export interface User {
  id: string
  username: string
  email: string
  name: string
  role: RoleKey
  roleRank: number
  status: UserStatus
  mustChangePassword: boolean
  // Filled for the signed-in account only.
  permissions?: string[]
  lastLoginAt: string | null
  createdAt: string
  updatedAt: string
  version: number
}

export interface RoleTranslation {
  name: string
  description: string
}

export interface RoleInfo {
  key: RoleKey
  name: string
  description: string
  translations: Record<string, RoleTranslation>
  rank: number
  builtin: boolean
  isDefault: boolean
  memberCount: number
  version: number
}

export interface CreateRolePayload {
  key: string
  name: string
  description: string
}

export interface UpdateRolePayload {
  name?: string
  description?: string
  isDefault?: boolean
  expectedVersion: number
}

export interface Permission {
  key: string
  name: string
  description: string
  category: string
  sortOrder: number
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

export type ReasoningEffort = '' | 'low' | 'medium' | 'high' | 'xhigh' | 'max'

export interface PresetOption {
  label: string
  value: number
}

export interface ProviderModel {
  id: string
  displayName: string
  contextWindows: PresetOption[]
  maxOutputTokens: number
  reasoningEfforts: ReasoningEffort[]
  tools: boolean
  vision: boolean
  enabled: boolean
}

export interface Provider {
  id: string
  slug: string
  name: string
  baseUrl: string
  enabled: boolean
  version: number
  models: ProviderModel[]
  credentialHint: string
  hasCredential: boolean
  createdAt: string
  updatedAt: string
}

export interface RemoteModel {
  id: string
  ownedBy?: string
}

export interface CreateProviderPayload {
  slug: string
  name: string
  baseUrl: string
  apiKey: string
  models: ProviderModel[]
  enabled: boolean
}

export interface UpdateProviderPayload {
  slug?: string
  name?: string
  baseUrl?: string
  apiKey?: string
  models?: ProviderModel[]
  enabled?: boolean
  expectedVersion: number
}

export interface ProbeResult {
  ok: boolean
  model: string
  reply: string
  latencyMs: number
  error?: string
}

export interface Conversation {
  id: string
  title: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  systemPrompt: string
  createdBy: string
  version: number
  createdAt: string
  updatedAt: string
}

export type MessageRole = 'user' | 'assistant'

// `seq` is the conversation's offset: a thread reads 1, 2, 3 in the order it
// happened. `streaming` is a reply still arriving, `partial` one that was cut short.
export type MessageStatus = 'streaming' | 'complete' | 'partial'

export interface ChatMessage {
  id: string
  conversationId: string
  role: MessageRole
  seq: number
  content: string
  status: MessageStatus
  errorCode?: string
  modelId: string
  reasoningEffort: ReasoningEffort
  contextWindow: number
  version: number
  createdAt: string
}

export interface CreateConversationPayload {
  title?: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  systemPrompt?: string
}
