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
  // The directory identity that opens the account; empty when it is detached or
  // when this deployment signs in with passwords.
  subject: string
  // Whether this deployment can open the account from its own form. It never
  // says anything about the secret itself.
  hasPassword: boolean
  // The password on file was typed by somebody else, so the account has to
  // replace it before the API will serve anything else. Always false where nobody
  // holds a password at all.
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
  // Whichever way in this deployment uses. A standalone one creates the account
  // with a first password; an external one with the identity that opens it.
  subject?: string
  password?: string
  role: RoleKey
  status: UserStatus
}

export interface UpdateUserPayload {
  username?: string
  email?: string
  name?: string
  role?: RoleKey
  status?: UserStatus
  // An empty string detaches the identity, which revokes access without
  // deleting the account the audit trail points at.
  subject?: string
  expectedVersion: number
}

export interface HealthInfo {
  status: string
  version: string
  env: string
  time: string
  uptimeSeconds: number
}

// Where the door is, asked before anyone is signed in. `loginUrl` and
// `logoutUrl` are the issuer's pages, empty when it does not publish them.
// Which door this deployment has. `standalone` serves its own form and signs its
// own cookie; `external` sends the browser to the issuer and holds no session of
// its own, so the URLs are the only thing to render there.
export type AuthMode = 'standalone' | 'external'

export interface AuthConfig {
  mode: AuthMode
  loginUrl: string
  logoutUrl: string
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

/**
 * A datasource is a connection the server opens on someone's behalf. `engine`
 * is the dialect, not the driver: StarRocks and Doris are opened with the MySQL
 * driver but are not MySQL, and what differs between them lives server-side.
 */
export interface DataSource {
  id: string
  slug: string
  name: string
  engine: string
  host: string
  port: number
  database: string
  username: string
  params: Record<string, string>
  enabled: boolean
  /**
   * On, and only the principals granted to this connection may query through it. The capability
   * decides what a person may do at all; this decides which connections they may do it on.
   */
  restricted: boolean
  version: number
  passwordHint: string
  hasPassword: boolean
  createdAt: string
  updatedAt: string
}

/**
 * One decision about one connection, to a person or to a group. A role is never a principal: a
 * role already decides capabilities, so a role grant would be a second way of writing down what
 * `role_permissions` says once.
 */
export interface DatasourceGrant {
  principalType: 'user' | 'group'
  principalId: string
  /** Filled by the server so a page draws names rather than uuids. */
  name?: string
}

/** One engine the server can open. `driver` is what actually talks to it. */
export interface Dialect {
  key: string
  driver: string
  defaultPort: number
}

export interface DataSourceProbe {
  ok: boolean
  latencyMs: number
  /** What the engine said when asked its version; empty when it never answered. */
  server: string
  error?: string
}

export interface CreateDataSourcePayload {
  slug: string
  name: string
  engine: string
  host: string
  port: number
  database: string
  username: string
  password: string
  params?: Record<string, string>
  enabled: boolean
  restricted?: boolean
}

export interface UpdateDataSourcePayload {
  slug?: string
  name?: string
  engine?: string
  host?: string
  port?: number
  database?: string
  username?: string
  password?: string
  params?: Record<string, string>
  enabled?: boolean
  restricted?: boolean
  expectedVersion: number
}

export interface TestDataSourcePayload {
  engine: string
  host: string
  port: number
  database: string
  username: string
  password?: string
  params?: Record<string, string>
  dataSourceId?: string
}

export interface Conversation {
  id: string
  title: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  systemPrompt: string
  /** Where this thread was started from, when it was started from an agent. The configuration
   *  above is a copy: the agent may be edited or deleted without changing this thread. */
  agentId?: string
  agentName?: string
  agentVersion?: number
  /** The allowlist copied from the agent. Null means every tool; an empty array means none. */
  tools: string[] | null
  asks: boolean
  starters?: string[]
  createdBy: string
  version: number
  createdAt: string
  updatedAt: string
}

/** A saved way of working: the model, instructions and tools a thread starts with. */
export interface Agent {
  id: string
  ownerId: string
  name: string
  description: string
  /** A glyph name, not a picture: the page maps it to whatever set it has. */
  icon: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  systemPrompt: string
  /** Null is every tool; an empty array is none. They are different answers. */
  tools: string[] | null
  asks: boolean
  starters: string[]
  version: number
  createdAt: string
  updatedAt: string
}

export interface AgentPayload {
  name: string
  description: string
  icon: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  systemPrompt: string
  tools: string[] | null
  asks: boolean
  starters: string[]
  expectedVersion?: number
}

/** One tool a domain offers, as the registry describes it to a person choosing tools. */
export interface ToolInfo {
  name: string
  description: string
  /** The domain that contributed it: memory, notes, datasources, datasets. */
  provider: string
  icon?: string
}

export type MessageRole = 'user' | 'assistant' | 'tool'

// `seq` is the conversation's offset: a thread reads 1, 2, 3 in the order it
// happened. `streaming` is a reply still arriving, `partial` one that was cut short.
export type MessageStatus = 'streaming' | 'complete' | 'partial'

/**
 * How full the conversation's window is. `used` is what the endpoint reported for the last
 * request; the three parts are that number apportioned by character share, because nothing in
 * this process counts tokens.
 */
/** One thing the assistant was asked to remember, kept across threads. */
export interface Memory {
  id: string
  ownerId: string
  content: string
  sourceConversationId?: string
  createdAt: string
  updatedAt: string
}

/** A thread's own scratchpad row: searched, never sent with a request. */
export interface Note {
  id: string
  conversationId: string
  content: string
  createdAt: string
  updatedAt: string
}

export interface ChatContext {
  window: number
  used: number
  system: number
  tools: number
  conversation: number
  /** False until a reply has reported usage — nothing is drawn before then. */
  measured: boolean
}

export interface ChatMessage {
  id: string
  conversationId: string
  role: MessageRole
  seq: number
  toolCallId?: string
  content: string
  /**
   * What produced this result, on a `tool` row: the tool's name, the glyph its author named for
   * it, and the arguments that author said were worth a reader's eye — already read out of the
   * raw arguments on the server, so the page does not have to know which field to look in.
   */
  call?: ToolCallView
  status: MessageStatus
  errorCode?: string
  modelId: string
  /** Who answered, copied at write time: the same model can be served by two providers. */
  provider: string
  reasoningEffort: ReasoningEffort
  contextWindow: number
  /** The working-out a thinking model kept on its own channel. Absent when it did not think. */
  reasoning?: string
  /** What this reply cost, as the endpoint reported it. Cached is part of the input. */
  usage: MessageUsage
  /** 1, -1, or 0 for nothing said. Withdrawing a rating is the absence of one. */
  feedback: number
  /**
   * Set on a summary the harness wrote: it stands in for every message up to this seq. Zero
   * on anything a person or a model actually said.
   */
  replacesThrough?: number
  version: number
  createdAt: string
}

/** The invocation behind a tool result, as the tool's author said it should read. */
export interface ToolCallView {
  name: string
  /** A glyph's name, not a glyph: which picture that is stays the page's business. */
  icon?: string
  summary?: string[]
  arguments: string
}

export interface MessageUsage {
  promptTokens: number
  completionTokens: number
  cachedTokens: number
  cacheWriteTokens: number
}

/** A turn parked on a question: the tool asked, the answer is the next message. */
export interface PendingQuestion {
  /** The parked tool call. Stable while the question is open, so the client can key on it. */
  id: string
  question: string
  options?: { label: string; description?: string }[]
  multiple?: boolean
}

export interface CreateConversationPayload {
  title?: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  systemPrompt?: string
  /** Starts the thread from a saved agent; the configuration is copied from it. */
  agentId?: string
}

/** A dataset is what a table means: typed columns, and the measures computed from them. */
export type DatasetKind = 'physical' | 'virtual'

export interface DatasetColumn {
  name: string
  /** The engine's own word for the type: `timestamptz`, `DECIMAL(18,2)`, `Nullable(Int32)`. */
  nativeType: string
  /**
   * The platform's classification of that word — text, number, boolean, date, time, datetime,
   * array, json, bitmap, hll, percentile, other. Every rule reads this rather than the native
   * name, so nothing has to guess `date|time` out of a string.
   */
  dataType: string
  /** A value derived from the other columns; empty for a plain one. */
  expression: string
  temporal: boolean
  filterable: boolean
  /** May its own value appear in the result — a dimension. Not "may I group by it". */
  dimension: boolean
  /**
   * How the column's values are written, as a bag of specs — a time's `kind` and `layout` or
   * `unit` and `tz`, and whatever else a format grows later. Empty for a plain column.
   */
  format: Record<string, unknown>
  aggregatable: boolean
  description: string
  /** Free-form labels: 'currency', 'pii', 'revenue'. */
  tags?: string[]
  position: number
}

export interface DatasetMeasure {
  name: string
  expression: string
  description: string
  tags?: string[]
  position: number
}

export interface Dataset {
  id: string
  slug: string
  name: string
  dataSourceId: string
  kind: DatasetKind
  schema: string
  table: string
  statement: string
  description: string
  enabled: boolean
  restricted: boolean
  version: number
  dataSourceSlug: string
  dataSourceName: string
  columnCount: number
  measureCount: number
  columns: DatasetColumn[]
  measures: DatasetMeasure[]
  createdAt: string
  updatedAt: string
}

/** What a dataset returns when it is looked at: columns, the first rows, and whether more existed. */
export interface DatasetPreview {
  columns: string[]
  rows: unknown[][]
  rowCount: number
  truncated: boolean
  elapsedMs: number
}

export interface DatasetPayload {
  slug: string
  name: string
  dataSourceId: string
  kind: DatasetKind
  schema?: string
  table?: string
  statement?: string
  description?: string
  enabled?: boolean
  restricted?: boolean
  columns: DatasetColumn[]
  measures: DatasetMeasure[]
}
