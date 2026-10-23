import type {
  Agent,
  AgentGrant,
  AgentPayload,
  AgentShareTargets,
  AuthConfig,
  CreateDataSourcePayload,
  CreateGroupPayload,
  CreateProviderPayload,
  CreateRolePayload,
  CreateUserPayload,
  DataSource,
  DataSourceProbe,
  Document,
  DocumentDraft,
  DocumentFormat,
  DocumentNode,
  DocumentPayload,
  Dataset,
  DatasetColumn,
  DatasetKind,
  DatasetPreview,
  DatasetAnswer,
  DatasetRange,
  DatasetPayload,
  DatasetShape,
  DatasourceGrant,
  Dialect,
  Group,
  GroupListQuery,
  HealthInfo,
  Memory,
  Note,
  Overview,
  Paginated,
  PendingQuestion,
  ChatContext,
  ChatMessage,
  Conversation,
  CreateConversationPayload,
  ProbeResult,
  Provider,
  RemoteModel,
  Permission,
  RoleInfo,
  TestDataSourcePayload,
  ToolInfo,
  TurnState,
  UpdateDataSourcePayload,
  UpdateGroupPayload,
  UpdateProviderPayload,
  UpdateRolePayload,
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

const LOCALE_KEY = 'facetivo.locale'

// The server localises rows that carry translations, so every request says which
// language it wants. Reading localStorage here keeps the client stateless: the
// header cannot drift from the active locale.
function acceptLanguage(): string {
  try {
    return localStorage.getItem(LOCALE_KEY) ?? 'en'
  } catch {
    return 'en'
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  if (!headers.has('Accept-Language')) {
    headers.set('Accept-Language', acceptLanguage())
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
  // Which door this deployment shows. Public: the login page asks before anyone
  // is signed in.
  authConfig: () => request<AuthConfig>('/auth/config'),

  // The standalone door. The session comes back as a cookie the API sets, so
  // nothing here keeps a token: the browser already has it and scripts cannot
  // read it.
  login: (identifier: string, password: string) =>
    request<{ user: User }>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ identifier, password }),
    }),

  logout: () => request<void>('/auth/logout', { method: 'POST' }),

  changePassword: (currentPassword: string, newPassword: string) =>
    request<void>('/auth/me/password', {
      method: 'PATCH',
      body: JSON.stringify({ currentPassword, newPassword }),
    }),

  resetPassword: (id: string, password: string) =>
    request<void>(`/users/${id}/password`, {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),

  updateProfile: (name: string) =>
    request<{ user: User }>('/auth/me', { method: 'PATCH', body: JSON.stringify({ name }) }),

  me: () => request<{ user: User }>('/auth/me'),

  health: () => request<HealthInfo>('/health'),

  overview: () => request<Overview>('/overview'),

  roles: () => request<{ items: RoleInfo[] }>('/roles'),

  createRole: (payload: CreateRolePayload) =>
    request<{ role: RoleInfo }>('/roles', { method: 'POST', body: JSON.stringify(payload) }),

  updateRole: (key: string, payload: UpdateRolePayload) =>
    request<{ role: RoleInfo }>(`/roles/${key}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteRole: (key: string, version: number) =>
    request<void>(`/roles/${key}${toQuery({ version })}`, { method: 'DELETE' }),

  permissions: () => request<{ items: Permission[] }>('/permissions'),

  rolePermissions: (key: string) => request<{ items: string[] }>(`/roles/${key}/permissions`),

  setRolePermissions: (key: string, payload: { permissions: string[]; expectedVersion: number }) =>
    request<{ role: RoleInfo }>(`/roles/${key}/permissions`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  roleMembers: (key: string) =>
    request<Paginated<User>>(`/roles/${key}/members${toQuery({ pageSize: 100 })}`),

  listProviders: (query: { q?: string; page?: number; pageSize?: number }) =>
    request<Paginated<Provider>>(`/providers${toQuery({ ...query })}`),

  createProvider: (payload: CreateProviderPayload) =>
    request<{ provider: Provider }>('/providers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateProvider: (id: string, payload: UpdateProviderPayload) =>
    request<{ provider: Provider }>(`/providers/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteProvider: (id: string, version: number) =>
    request<void>(`/providers/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  discoverProviderModels: (id: string) =>
    request<{ items: RemoteModel[] }>(`/providers/${id}/models`, { method: 'POST' }),

  discoverDraft: (payload: { baseUrl: string; apiKey?: string; providerId?: string }) =>
    request<{ items: RemoteModel[] }>('/providers/discover', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // A database the platform can reach but does not own: listed and edited here, and probed
  // through the server, which is the only side that ever opens a socket to it.
  listDataSources: (query: { q?: string; page?: number; pageSize?: number }) =>
    request<Paginated<DataSource>>(`/datasources${toQuery({ ...query })}`),

  // What the server can open. The console draws its engine picker from this, so
  // a dialect added server-side shows up without a console change.
  dialects: () => request<{ items: Dialect[] }>('/datasources/dialects'),

  createDataSource: (payload: CreateDataSourcePayload) =>
    request<{ dataSource: DataSource }>('/datasources', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateDataSource: (id: string, payload: UpdateDataSourcePayload) =>
    request<{ dataSource: DataSource }>(`/datasources/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteDataSource: (id: string, version: number) =>
    request<void>(`/datasources/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  testDataSource: (id: string) =>
    request<DataSourceProbe>(`/datasources/${id}/test`, { method: 'POST' }),

  // Who may query through this connection. PUT is the whole list: a page showing four names and
  // a request saying "these four" is one decision, not four.
  dataSourceGrants: (id: string) =>
    request<{ grants: DatasourceGrant[] }>(`/datasources/${id}/grants`),

  setDataSourceGrants: (id: string, grants: DatasourceGrant[]) =>
    request<{ grants: DatasourceGrant[] }>(`/datasources/${id}/grants`, {
      method: 'PUT',
      body: JSON.stringify({ grants }),
    }),

  // The semantic layer: what a table means rather than where it is. `suggest` asks the source
  // what columns it has, so a form starts filled in rather than typed from memory.
  listDatasets: (query: { q?: string; dataSourceId?: string; page?: number; pageSize?: number }) =>
    request<Paginated<Dataset>>(`/datasets${toQuery({ ...query })}`),

  dataset: (id: string) => request<{ dataset: Dataset }>(`/datasets/${id}`),

  createDataset: (payload: DatasetPayload) =>
    request<{ dataset: Dataset }>('/datasets', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateDataset: (id: string, payload: DatasetPayload & { expectedVersion: number }) =>
    request<{ dataset: Dataset }>(`/datasets/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteDataset: (id: string, version: number) =>
    request<void>(`/datasets/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  suggestDatasetColumns: (payload: {
    dataSourceId: string
    kind: DatasetKind
    schema?: string
    table?: string
    statement?: string
  }) =>
    request<{ columns: DatasetColumn[] }>('/datasets/suggest', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Runs the dataset before it is saved: the table, or the query as a subquery. Reading the columns
  // proves the SQL parses; this proves it returns what was meant.
  previewDataset: (payload: {
    dataSourceId: string
    kind: DatasetKind
    schema?: string
    table?: string
    statement?: string
    limit?: number
  }) =>
    request<DatasetPreview>('/datasets/preview', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // One question about one dataset, written as a tree rather than as SQL. A chart fence in a
  // markdown block and the tool that answers a conversation both arrive here.
  askDataset: (dataset: string, question: Record<string, unknown>, range?: DatasetRange) =>
    request<DatasetAnswer>('/datasets/ask', {
      method: 'POST',
      body: JSON.stringify({
        ...question,
        // The fence names the dataset; a `from` inside the question would be a second opinion
        // about which one it is.
        from: { dataset },
        // And the window sits beside the question for the same reason the dataset does: it is not
        // part of what is asked. Sent only when there is one, so a plain question stays a plain
        // question on the wire.
        ...(range ? { range } : {}),
      }),
    }),

  // What a drawing reads before it knows what to put over a column: the columns by the name a
  // question writes, and the display name each carries. The answer only carries keys.
  datasetShape: (slug: string) =>
    request<{ dataset: DatasetShape }>(`/datasets/${encodeURIComponent(slug)}/shape`),

  datasetGrants: (id: string) => request<{ grants: DatasourceGrant[] }>(`/datasets/${id}/grants`),
  setDatasetGrants: (id: string, grants: DatasourceGrant[]) =>
    request<{ grants: DatasourceGrant[] }>(`/datasets/${id}/grants`, {
      method: 'PUT',
      body: JSON.stringify({ grants }),
    }),

  // Probes a connection that is not saved yet, so a form can be checked first.
  // An empty password with a dataSourceId reuses the stored one.
  testDataSourceDraft: (payload: TestDataSourcePayload) =>
    request<DataSourceProbe>('/datasources/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Memory is the caller's own: nothing here takes an owner, because the owner is who asks.
  listMemories: (query?: string) =>
    request<{ items: Memory[] }>(`/memories${toQuery({ query })}`),

  createMemory: (content: string) =>
    request<{ memory: Memory }>('/memories', {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  deleteMemory: (id: string) => request<void>(`/memories/${id}`, { method: 'DELETE' }),

  // Notes belong to a thread: same shape as memory, different owner and lifetime.
  listNotes: (conversationId: string, query?: string) =>
    request<{ items: Note[] }>(
      `/conversations/${conversationId}/notes${toQuery({ query })}`,
    ),

  createNote: (conversationId: string, content: string) =>
    request<{ note: Note }>(`/conversations/${conversationId}/notes`, {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  deleteNote: (conversationId: string, id: string) =>
    request<void>(`/conversations/${conversationId}/notes/${id}`, { method: 'DELETE' }),

  // A saved way of working. The tool catalogue comes from the registry rather than a table kept
  // in this page: a page's copy of what a tool does would be somebody else's knowledge, and the
  // one place that knows what a tool means is the domain that wrote it.
  listTools: () => request<{ items: ToolInfo[] }>('/tools'),

  listAgents: () => request<{ items: Agent[] }>('/agents'),

  getAgent: (id: string) => request<{ agent: Agent }>(`/agents/${id}`),

  createAgent: (payload: AgentPayload) =>
    request<{ agent: Agent }>('/agents', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateAgent: (id: string, payload: AgentPayload & { expectedVersion: number }) =>
    request<{ agent: Agent }>(`/agents/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteAgent: (id: string, version: number) =>
    request<void>(`/agents/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  // The thread copies the agent's configuration here, on the server: the page cannot be the
  // place that decides what a thread was made from.
  startAgentConversation: (id: string) =>
    request<{ conversation: Conversation }>(`/agents/${id}/conversations`, { method: 'POST' }),

  agentShareTargets: (query: string) =>
    request<AgentShareTargets>(`/agents/share-targets?q=${encodeURIComponent(query)}`),

  listAgentGrants: (id: string) =>
    request<{ grants: AgentGrant[] }>(`/agents/${id}/grants`),

  setAgentGrants: (id: string, grants: AgentGrant[]) =>
    request<{ grants: AgentGrant[] }>(`/agents/${id}/grants`, {
      method: 'PUT',
      body: JSON.stringify({ grants }),
    }),

  // Pages. The list is flat because the tree is a shape the page paints, not a shape the server
  // decides — and a nested reply would have to answer what happens to a page whose parent is gone.
  listDocuments: () => request<{ items: DocumentNode[] }>('/documents'),

  // One request returns both, because the editor cannot open without knowing which of the two it
  // is showing: the page as published, or the copy its writer still has open.
  getDocument: (slug: string) =>
    request<{ document: Document; draft: DocumentDraft | null }>(
      `/documents/${encodeURIComponent(slug)}`,
    ),

  // Written every couple of seconds while typing. No version check: it is one writer's own row.
  saveDraft: (slug: string, payload: { title: string; body: string }) =>
    request<{ draft: DocumentDraft }>(`/documents/${encodeURIComponent(slug)}/draft`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  discardDraft: (slug: string) =>
    request<void>(`/documents/${encodeURIComponent(slug)}/draft`, { method: 'DELETE' }),

  // A page may be created with its first draft in the same request; a body left out starts it empty.
  createDocument: (payload: {
    title?: string
    body?: string
    format?: DocumentFormat
    parentId?: string | null
    /** The group whose tree the page is created in; null or absent is the caller's own. */
    groupId?: string | null
  }) =>
    request<{ document: Document }>('/documents', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // One save, and the version it was made against: a second tab that saves on top of an edit it
  // never saw is told so rather than silently winning.
  updateDocument: (slug: string, payload: DocumentPayload) =>
    request<{ document: Document }>(`/documents/${encodeURIComponent(slug)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  // Both gestures of a drag: a new parent, and a place among that parent's children. Children
  // follow their parent, so moving a page moves its subtree.
  moveDocument: (slug: string, payload: { parentId: string | null; beforeId: string | null }) =>
    request<{ document: Document }>(`/documents/${encodeURIComponent(slug)}/move`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteDocument: (slug: string, version: number) =>
    request<void>(`/documents/${encodeURIComponent(slug)}${toQuery({ version })}`, {
      method: 'DELETE',
    }),

  listConversations: (params?: { cursor?: string; limit?: number }) =>
    request<{ items: Conversation[]; nextCursor: string }>(
      `/conversations${toQuery({ cursor: params?.cursor, limit: params?.limit })}`,
    ),

  // One conversation on its own. The list is paged, so a link can point at a thread the
  // first page does not carry.
  getConversation: (id: string) =>
    request<{ conversation: Conversation }>(`/conversations/${id}`),

  // A stop is a request against the conversation, not against the socket: the writer
  // may be in another process, and the browser has no id for a reply that has not
  // started yet. The stream itself ends once the writer notices.
  cancelConversation: (id: string) =>
    request<void>(`/conversations/${id}/cancel`, { method: 'POST' }),

  createConversation: (payload: CreateConversationPayload) =>
    request<{ conversation: Conversation }>('/conversations', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateConversation: (id: string, payload: Partial<CreateConversationPayload> & { expectedVersion?: number }) =>
    request<{ conversation: Conversation }>(`/conversations/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteConversation: (id: string, version: number) =>
    request<void>(`/conversations/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  listMessages: (id: string) =>
    request<{
      items: ChatMessage[]
      pending: PendingQuestion | null
      context: ChatContext
      turn: TurnState
    }>(`/conversations/${id}/messages`),

  // 1 up, -1 down, 0 withdrawn. The response is empty: the page already drew the choice.
  rateMessage: (id: string, rating: number) =>
    request<void>(`/messages/${id}/feedback`, {
      method: 'PUT',
      body: JSON.stringify({ rating }),
    }),

  testProvider: (id: string) =>
    request<ProbeResult>(`/providers/${id}/test`, { method: 'POST' }),

  listUsers: (query: UserListQuery) =>
    request<Paginated<User>>(`/users${toQuery({ ...query })}`),

  getUser: (id: string) => request<{ user: User }>(`/users/${id}`),

  createUser: (payload: CreateUserPayload) =>
    request<{ user: User }>('/users', { method: 'POST', body: JSON.stringify(payload) }),

  updateUser: (id: string, payload: UpdateUserPayload) =>
    request<{ user: User }>(`/users/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),

  deleteUser: (id: string, version: number) =>
    request<void>(`/users/${id}${toQuery({ version })}`, { method: 'DELETE' }),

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
