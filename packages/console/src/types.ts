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

export interface ContentLanguageSetting {
  locale: string
  version: number
}

export interface ContentLanguageReview {
  gaps: { kind: 'agent' | 'dataset' | 'dashboard' | 'role'; id: string; name: string; field: string; ownerName?: string; spaceName?: string }[]
  total: number
}

export interface RoleInfo {
  defaultLocale?: string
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
  name?: string
  description?: string
  translations?: Record<string, RoleTranslation>
}

export interface UpdateRolePayload {
  name?: string
  description?: string
  translations?: Record<string, RoleTranslation>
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
  /** Who made it: the person who decides who is in it. Empty on groups older than the column. */
  createdBy?: string
  /** Whether the workspace is open to all signed-in users. */
  everyone: boolean
  /** What this space works by, said once for the space: a section of every thread's prompt. */
  instructions: string
  memberCount: number
  createdAt: string
  updatedAt: string
  version: number
}

export interface GroupListQuery {
  q?: string
  /** '1' asks for the groups the caller is in; the console leaves it out and sees every group. */
  mine?: '1'
  page?: number
  pageSize?: number
}

export interface CreateGroupPayload {
  name: string
  description?: string
  everyone?: boolean
}

/** One message as a share publishes it: what it said, and the calls behind it when included. */
export interface SharedMessage {
  position: number
  role: string
  content: string
  tools?: Array<{ name: string; arguments?: string; result?: string; status: string; errorCode?: string }>
}

export interface SharedConversation {
  token: string
  title: string
  createdAt: string
  /** The link stops working then, whatever else happens. */
  expiresAt: string
  items: SharedMessage[]
}

export interface ConversationShareSummary {
  token: string
  title: string
  items: number
  includeTools: boolean
  createdAt: string
  expiresAt: string
}

/** What a member may do in the space. Managers run it; members work in it. */
export type GroupMemberRole = 'manager' | 'member'

export interface GroupMember extends User {
  role: GroupMemberRole
}

export interface UpdateGroupPayload {
  name?: string
  description?: string
  everyone?: boolean
  instructions?: string
  expectedVersion: number
}

export interface Paginated<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
}

export interface UserListQuery {
  excludeGroupId?: string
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
  /**
   * What this model may be picked for. `utility` answers the small questions — naming a
   * conversation, summarising one — and is not offered as somebody's chat model. Empty means chat.
   */
  purpose?: 'chat' | 'utility'
}

export interface Provider {
  id: string
  slug: string
  name: string
  kind: ProviderKind
  // A YAML fragment merged into the request's extra fields, `{{effort}}` standing where the chosen
  // effort goes. Empty means nothing is sent.
  reasoning: string
  // Whether the request prefix is marked worth keeping. Bedrock only.
  cache: boolean
  baseUrl: string
  region?: string
  enabled: boolean
  version: number
  models: ProviderModel[]
  credentialHint: string
  hasCredential: boolean
  createdAt: string
  updatedAt: string
}

// A preset is a playbook (a flow; a context holds 0 or 1) or a guideline (a constraint; a context
// holds any number). They are the same shape because they are the same thing — a titled piece of
// text — and only the assembly rule differs.
export type PresetKind = 'playbook' | 'guideline'

export interface Preset {
  id: string
  ownerId: string
  groupId?: string
  key: string
  kind: PresetKind
  title: string
  body: string
  enabled: boolean
  version: number
  createdAt: string
  updatedAt: string
}

// What one conversation has installed, by preset id.
export interface PresetAssembly {
  playbook?: string
  guidelines?: string[]
}

export interface HandbookDefaults {
  playbookId?: string
  guidelineIds: string[]
  briefIds: string[]
}

export interface HandbookOverrides {
  playbookMode: 'inherit' | 'replace' | 'remove'
  playbookId?: string
  addedGuidelineIds: string[]
  removedGuidelineIds: string[]
  addedBriefIds: string[]
  removedBriefIds: string[]
}

export interface HandbookDefaultEntry {
  id: string
  title: string
  kind: 'brief' | PresetKind
}

export interface GroupHandbookSettings {
  defaults: HandbookDefaults
  version: number
  entries?: HandbookDefaultEntry[]
}

export interface EffectiveHandbookDefaults {
  effective: HandbookDefaults
  briefs: Pick<BriefSummary, 'id' | 'title' | 'version'>[]
}

export interface AgentHandbookSettings {
  groupDefaults: HandbookDefaults
  overrides: HandbookOverrides
  effective: HandbookDefaults
  version: number
  entries?: HandbookDefaultEntry[]
}

export interface PresetPayload {
  key: string
  kind: PresetKind
  title: string
  body: string
  enabled?: boolean
  groupId?: string
  expectedVersion?: number
}

export interface BriefSummary {
  id: string
  ownerId: string
  groupId?: string
  title: string
  source: string
  applicability: string
  effectiveFrom?: string
  effectiveUntil?: string
  published: boolean
  version: number
  createdAt: string
  updatedAt: string
}

export interface Brief extends BriefSummary {
  body: string
}

export interface BriefInput {
  title: string
  body: string
  source?: string
  applicability?: string
  effectiveFrom?: string
  effectiveUntil?: string
  published?: boolean
  groupId?: string
  expectedVersion?: number
}

export interface BriefImportInput {
  groupId?: string
  rows: Omit<BriefInput, 'groupId' | 'expectedVersion'>[]
  preview?: boolean
}

export interface BriefImportResult {
  rows: {
    index: number
    status: 'ready' | 'duplicate' | 'invalid' | 'imported'
    errors?: Record<string, string>
  }[]
  imported: number
}

export interface BriefReference {
  id: string
  title: string
  version: number
  href: string
  source?: string
}

// What an endpoint speaks. `openai` is any endpoint on the OpenAI wire; `bedrock` is AWS Bedrock,
// which names a region instead of a URL and takes its credential from the AWS chain.
export type ProviderKind = 'openai' | 'bedrock'

export interface RemoteModel {
  id: string
  ownedBy?: string
}

export interface CreateProviderPayload {
  slug: string
  name: string
  kind: ProviderKind
  // A YAML fragment merged into the request's extra fields, `{{effort}}` standing where the chosen
  // effort goes. Empty means nothing is sent.
  reasoning: string
  cache: boolean
  baseUrl: string
  region?: string
  apiKey: string
  models: ProviderModel[]
  enabled: boolean
}

export interface UpdateProviderPayload {
  slug?: string
  name?: string
  kind?: ProviderKind
  reasoning?: string
  cache?: boolean
  baseUrl?: string
  region?: string
  apiKey?: string
  models?: ProviderModel[]
  enabled?: boolean
  expectedVersion: number
}

// Which model names a conversation, as a platform setting. Both ids empty means
// titles are not generated at all; a version guards the write.
export interface TitleModel {
  providerId: string
  modelId: string
  version: number
}

export interface ProbeResult {
  ok: boolean
  model: string
  reply: string
  latencyMs: number
  error?: string
}

export interface SQLRunPolicy {
  concurrency: number
  queueTimeoutSeconds: number
  executionTimeoutSeconds: number
}

export interface SQLRunInput {
  sql: string
  groupId?: string
  domainId?: string
  script?: boolean
  maxRows?: number
  submitKey: string
}

export type SQLRunStatus = 'queued' | 'running' | 'cancelling' | 'succeeded' | 'failed' | 'cancelled' | 'timed_out' | 'interrupted'

export interface MetricViolation {
  metric: string
  dataset: string
  alias?: string
  conditions: string[]
  mode: 'all' | 'any'
  reason: 'missing' | 'widened'
  issue?: 'or' | 'negated' | 'predicate'
  line?: number
  column?: number
}

export interface SQLRunError {
  details?: { violations?: MetricViolation[]; panelId?: string }
  code: string
  message: string
  fields?: Record<string, string>
}

export interface SQLRunResult {
  position: number
  kind: 'table' | 'command' | 'error'
  columns?: string[]
  rowCount: number
  truncated: boolean
  command?: string
  affectedRows?: number
  error?: SQLRunError
}

export interface SQLRun {
  id: string
  sql: string
  groupId?: string
  domainId?: string
  script: boolean
  maxRows: number
  timeoutSeconds: number
  status: SQLRunStatus
  queuedAt: string
  startedAt?: string
  finishedAt?: string
  expiresAt?: string
  error?: SQLRunError
  resultsTruncated: boolean
  results?: SQLRunResult[]
}

export interface SQLResultPage {
  rows: unknown[][]
  total: number
  offset: number
}

/** One entry in a connection's catalogue: the schema it lives in, its name, and its kind. */
export interface DataSourceTable {
  schema: string
  name: string
  type: string
}

/**
 * A datasource is a connection the server opens on someone's behalf. `engine`
 * is the dialect, not the driver: StarRocks uses the MySQL driver and its own SQL dialect.
 */
export type PrometheusAuthMode = 'none' | 'basic' | 'bearer' | 'sigv4'

export interface PrometheusAuth {
  mode: PrometheusAuthMode
  username?: string
  region?: string
  service?: string
  credentials?: 'default' | 'static'
}

export interface PrometheusConnectionInput {
  name: string
  baseUrl: string
  auth: PrometheusAuth
  restricted: boolean
  grants: DatasourceGrant[]
  allowPersonal: boolean
  credential?: {
    password?: string
    token?: string
    accessKeyId?: string
    secretAccessKey?: string
    sessionToken?: string
  }
  version?: number
}

export interface PrometheusConnection extends Omit<PrometheusConnectionInput, 'credential' | 'version'> {
  id: string
  hasCredential: boolean
  version: number
}

export interface PrometheusConnectionRef {
  id: string
  name: string
}

export interface PrometheusMetricPattern {
  id: string
  connectionId: string
  name: string
  pattern: string
  guidance?: string
  default: boolean
}

export interface PrometheusWorkspacePatterns {
  limited: boolean
  patterns: PrometheusMetricPattern[]
  version: number
}

export interface PrometheusAgentPatterns {
  custom: boolean
  patternIds: string[]
  version: number
}

export interface PrometheusMetrics {
  names: string[]
  nextCursor?: string
  truncated?: boolean
}

export interface PrometheusRunInput {
  expression: string
  at?: string
  start?: string
  end?: string
  stepSeconds?: number
}

export interface PrometheusResult {
  type: 'matrix' | 'vector' | 'scalar' | 'string'
  series: {
    labels: Record<string, string>
    samples: { time: number; value: string }[]
  }[]
  truncated?: boolean
  warnings?: string[]
}

export interface DataSource {
  id: string
  slug: string
  name: string
  engine: string
  host: string
  port: number
  database: string
  /** The external catalog on the engines that have one; empty everywhere else. */
  catalog: string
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
  // True where the database name is the connection rather than a default: the form has to fill it
  // in. The server says which engines those are, so this is read rather than decided here.
  requiresDatabase: boolean
  /** True where tables can live outside the engine, under a named catalog. */
  supportsCatalog: boolean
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
  catalog?: string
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
  catalog?: string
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
  catalog?: string
  username: string
  password?: string
  params?: Record<string, string>
  dataSourceId?: string
}

export interface Conversation {
  /** The group this thread works in; empty is personal. */
  groupId?: string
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
  /** The agent's language map, copied whole; the page picks a set. */
  starters?: StarterSets
  /** The agent's fallback content language, copied with the starter map. */
  agentDefaultLocale?: string
  externalThread?: boolean
  createdBy: string
  version: number
  createdAt: string
  updatedAt: string
}

/** The questions a blank thread suggests, keyed by interface language. `*` is the author's
 *  fallback for a reader whose language has no set. */
export type StarterSets = Record<string, string[]>

/** Who may use an agent beyond its owner. Private means grants only; platform means everybody. */
export type AgentVisibility = 'private' | 'platform'

/** How the reader reached this agent, computed by the API rather than stored. */
export type AgentAccess = 'owner' | 'shared' | 'platform'

/** A saved way of working: the model, instructions and tools a thread starts with. */
export interface Agent {
  id: string
  ownerId: string
  /** The group it belongs to; empty is personal. */
  groupId?: string
  customDataScope?: boolean
  /** Authored copy keyed by content language; the default locale is the reader's fallback. */
  name: Record<string, string>
  description: Record<string, string>
  /** One of the interface languages; the fallback and the unique-name source. */
  defaultLocale: string
  /** Behaviour, shared by every language: one prompt, not a map. */
  systemPrompt: string
  /** A glyph name, not a picture: the page maps it to whatever set it has. */
  icon: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  /** Null is every tool; an empty array is none. They are different answers. */
  tools: string[] | null
  externalTools?: string[]
  asks: boolean
  starters: StarterSets
  /** Private (owner and grants) or open to every active account. */
  visibility: AgentVisibility
  /** Owner, a grant, or the platform. The page draws the first as editable and the rest as
   *  read-only; the API enforces the same distinction. */
  access: AgentAccess
  ownerName?: string
  version: number
  createdAt: string
  updatedAt: string
}

export interface AgentDataScope {
  datasetIds: string[]
  domainIds: string[]
}

/** One use decision about one agent: a person or a group, with the name read back. */
export interface AgentGrant {
  principalType: 'user' | 'group'
  principalId: string
  name?: string
}

/** What the sharing dialog searches: people by name or username, and groups the caller may name. */
export interface AgentShareTargets {
  users: { id: string; name: string; username: string }[]
  groups: { id: string; name: string }[]
  nextPage?: number
}

export interface AgentPayload {
  /** The group the agent is created in; empty is the caller's own. */
  groupId?: string
  name: Record<string, string>
  description: Record<string, string>
  defaultLocale: string
  systemPrompt: string
  icon: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  tools: string[] | null
  externalTools?: string[]
  asks: boolean
  starters: StarterSets
  visibility: AgentVisibility
  expectedVersion?: number
}

/**
 * How a page's body is read. It is a property of the page rather than a view setting: the same
 * characters read as markdown are not the same page as those characters read as HTML.
 */
export type DocumentFormat = 'markdown' | 'html'

/**
 * Who may read a page besides the people it belongs to. It is visibility, not permission: a public
 * page is opened by anybody here who has its slug, and written by the same people as before.
 */
export type DocumentVisibility = 'private' | 'public'

export interface DocumentNode {
  id: string
  /** Whose page it is: taking one out of a group is its owner's decision, not a member's. */
  ownerId: string
  parentId: string | null
  /** The group that owns this page, or null for a personal one. */
  groupId: string | null
  position: number
  title: string
  slug: string
  /** Also what the page looks like in a tree: markup is a different kind of page. */
  format: DocumentFormat
  visibility: DocumentVisibility
  version: number
  updatedAt: string
}

export interface DocumentLibraryEntry {
  id: string
  title: string
  slug: string
  format: DocumentFormat
  hasDraft: boolean
  editedAt: string
}

/** One page, body and all. */
export interface Document {
  id: string
  ownerId: string
  /** The group that owns this page, or null for a personal one. */
  groupId: string | null
  parentId: string | null
  position: number
  title: string
  slug: string
  format: DocumentFormat
  visibility: DocumentVisibility
  body: string
  /** The digest of `body`, written with it: what "this page, this text" means to a run consent. */
  bodySha256: string
  published: boolean
  version: number
  createdAt: string
  updatedAt: string
  /**
   * Whether this reader may write it. The server's answer rather than one worked out here: a page
   * anybody may read is written only by the people it belongs to, and the pane has to open in the
   * right room.
   */
  canEdit: boolean
}

/** The page as its writer is writing it, before it is published. */
export interface DocumentDraft {
  documentId: string
  ownerId: string
  title: string
  body: string
  /** The digest of `body`, written with it. A page is allowed to run by body, not by address. */
  bodySha256: string
  baseVersion: number
  needsReview: boolean
  /** The order of the writes to this draft, counting from 1: a newer number is newer text. */
  seq: number
  updatedAt: string
}

export interface AssetVersionSummary {
  version: number
  createdAt: string
  createdBy?: string
  createdByName?: string
  restoredFromVersion?: number
}

export interface AssetVersionPage<T extends AssetVersionSummary> {
  items: T[]
  currentVersion: number
  nextBefore?: number
}

export interface DocumentVersionSummary extends AssetVersionSummary {
  title: string
}

export interface DocumentVersion extends DocumentVersionSummary {
  format: DocumentFormat
  body: string
}

/**
 * What one save sends. Everything but the version is optional: the editor may save the body
 * without touching the title, and a save that sent "" for an absent title would rename the page.
 */
export interface DocumentPayload {
  draftRevision?: { seq: number; updatedAt?: string }
  title?: string
  body?: string
  /** Absent leaves the page as it is: declaring a format does not rewrite the body. */
  format?: DocumentFormat
  /** Absent leaves it as it is; only the page's owner may change it. */
  visibility?: DocumentVisibility
  /** The name the page is called by in a conversation. Unique inside its home, not across the
   *  platform; a clash is refused rather than numbered. Absent leaves it as it is. */
  slug?: string
  parentId?: string | null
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

export type MessageRole = 'user' | 'assistant' | 'reasoning' | 'tool_call' | 'tool_result' | 'tool'

// `seq` is the conversation's offset: a thread reads 1, 2, 3 in the order it
// happened. `streaming` is a reply still arriving, `partial` one that was cut short.
export type MessageStatus = 'streaming' | 'complete' | 'partial'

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

/** Projected input for the next model request. Older events only report a measured total. */
export interface ChatContext {
  window: number
  used: number
  system: number
  tools: number
  conversation: number
  toolCalls?: number
  toolResults?: number
  reasoning?: number
  attachments?: number
  estimated?: boolean
  lastPrompt?: number
  measured: boolean
}

export interface ChatMessage {
  id: string
  conversationId: string
  turnId?: string
  stepIndex?: number
  role: MessageRole
  seq: number
  toolCallId?: string
  content: string
  briefs?: BriefReference[]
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
  version?: number
  turnId?: string
  kind?: 'oauth'
  connectionName?: string
}

export type ConversationTurnStatus = 'queued' | 'running' | 'waiting' | 'completed' | 'failed' | 'cancelled' | 'interrupted'

export interface ConversationTurn {
  id: string
  conversationId: string
  userMessageId: string
  clientMessageId: string
  status: ConversationTurnStatus
  stepIndex: number
  version: number
  cancelRequestedAt?: string
  errorCode?: string
  errorMessage?: string
  createdAt: string
  updatedAt: string
}

export interface ConversationTool {
  id: string
  conversationId: string
  turnId?: string
  name: string
  arguments: string
  result?: string
  resultMessageId?: string
  status: 'pending' | 'ok' | 'failed' | 'awaiting_input' | 'cancelled' | 'interrupted'
  errorCode?: string
  version: number
  createdAt: string
  finishedAt?: string
}

export interface ConversationSnapshot {
  conversation: Conversation
  items: ChatMessage[]
  tools: ConversationTool[]
  turn: ConversationTurn | null
  pending: PendingQuestion | null
  context: ChatContext
  cursor: number
}

export type ConversationEvent = { cursor: number; conversationId: string } & (
  | { type: 'message.upsert'; message: ChatMessage }
  | { type: 'message.delta'; messageId: string; text: string }
  | { type: 'tool.upsert'; tool: ConversationTool }
  | { type: 'turn.upsert'; turn: ConversationTurn }
  | { type: 'conversation.upsert'; conversation: Conversation }
  | { type: 'context.upsert'; context: ChatContext }
)

export interface CreateConversationPayload {
  title?: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  systemPrompt?: string
  /** Starts the thread from a saved agent; the configuration is copied from it. */
  agentId?: string
  /** The group this thread works in; empty is personal. */
  groupId?: string
}

/** A dataset is what a table means: typed columns, and the measures computed from them. */
export type DatasetKind = 'physical' | 'virtual' | 'table'
export type DatasetResultMode = 'detail' | 'aggregate'

export interface DatasetShardCoordinate {
  datasource: string
  database: string
  catalog?: string
  schema?: string
  table: string
}

export interface DatasetShardTable extends DatasetShardCoordinate {
  dataSourceId: string
}

export interface DatasetShardRoute {
  script: string
  tables: DatasetShardTable[]
  allowFanout?: boolean
}

export interface DatasetDomainSharding {
  keys: string[]
  script?: string
  allowFanout?: boolean
  tables?: Record<string, DatasetShardTable[]>
}

export type DataType =
  | 'text' | 'number' | 'boolean' | 'date' | 'time' | 'datetime' | 'instant'
  | 'struct' | 'array' | 'map' | 'json' | 'bitmap' | 'hll' | 'percentile' | 'other'
  | `map<${string}>`
  | (string & {})

export interface DatasetColumn {
  /** Local source name; element/key/value may be unnamed because their node defines the role. */
  name: string
  fields?: DatasetColumn[]
  element?: DatasetColumn
  key?: DatasetColumn
  value?: DatasetColumn
  /** The engine's own word for the type: `timestamptz`, `DECIMAL(18,2)`, `Nullable(Int32)`. */
  nativeType: string
  /**
   * The platform's classification of that word — text, number, boolean, date, time, datetime,
   * instant, struct, array, map, json, bitmap, hll, percentile, other. Every rule reads this rather than the native
   * name, so nothing has to guess `date|time` out of a string.
   */
  dataType: DataType
  /** A value derived from the other columns; empty for a plain one. */
  expression: string
  temporal: boolean
  filterable: boolean
  /** Allows raw values, grouping and sorting. */
  dimension: boolean
  /**
   * Whether a question may list this map's keys. A lookup by key and learning every key name are
   * different questions: a key can name a condition that a single value would not reveal.
   */
  allowMapKeys?: boolean
  /**
   * How the column's values are written, as a bag of specs — a time's `kind` and `layout` or
   * `unit` and `tz`, and whatever else a format grows later. Empty for a plain column.
   */
  format: Record<string, unknown>
  aggregatable: boolean
  /** What the column means, per interface language — authored text, like the display name. */
  description: Record<string, string>
  /**
   * The column's display name per language. The name above stays the machine's — an expression is
   * written with it and a question refers to it — so a label is never a rename.
   */
  labels?: Record<string, string>
  /** Free-form labels: 'currency', 'pii', 'revenue'. */
  tags?: string[]
  position: number
}

export interface DatasetMeasure {
  name: string
  expression: string
  bindExpression?: boolean
  /** What the number is made of, per interface language. */
  description: Record<string, string>
  /** The measure's display name per language, for the same reason a column has one. */
  labels?: Record<string, string>
  tags?: string[]
  position: number
}

/** One kind of thing over a window. The kind, not the instance: ids belong to a session. */
export interface EntityUsage {
  entity: string
  /** Every open. */
  views: number
  /** One per visit: a tab's run. */
  visits: number
  /** One per account — the same three numbers differ by what they count. */
  people: number
  /** Null when no visit left a duration: a page opened and closed is not zero seconds. */
  dwellP50Ms: number | null
  dwellP90Ms: number | null
  dwellAvgMs: number | null
}

export interface ConversationFacts {
  conversations: number
  withQueries: number
  queries: number
  failed: number
  sqlPerConversation: number
  p90SqlPerConversation: number
}

export interface DatasetFailure {
  dataset: string
  failed: number
  total: number
}

/** A half-open interval of instants. tz controls the day boundaries in the trend. */
export interface UsageWindow {
  from: string
  to: string
  tz: string
}

export interface UsageScope extends UsageWindow {
  path?: string
  start?: boolean
  end?: boolean
}

export interface ActivityPaging {
  offset: number
  pageSize: number
}

export type ActivityPage<T> = Pick<Paginated<T>, 'items' | 'total'>

export interface TokenCounts extends MessageUsage {
  totalTokens: number
  requests: number
  summaryTokens: number
  titleTokens: number
}

export interface TokenAccount {
  actorId: string
  username: string
  name: string
}

export type TokenUsageRow = TokenCounts & { account?: TokenAccount; modelId?: string }
export interface TokenReport extends ActivityPage<TokenUsageRow> {
  actor?: TokenAccount
  totals: TokenCounts
  days: (TokenCounts & { date: string })[]
}

export interface UsageTotals {
  people: number
  visits: number
  views: number
  clicks: number
  visibleMs: number | null
}

export interface DailyUsage extends Omit<UsageTotals, 'visibleMs'> {
  date: string
}

export interface SessionUsage {
  actorId?: string
  name?: string
  sessionId: string
  visitId: string
  events: number
  views: number
  matches: number
  firstMatch: number
  preview: string[]
  startedAt: string
  endedAt: string
  visibleMs: number | null
}

export interface SessionStep {
  occurredAt: string
  name: 'page.view' | 'ui.click'
  entity: string
  entityId?: string
  props: { target?: string; visibleMs?: number }
  matched: boolean
  inPath: boolean
}

export interface PersonUsage {
  actorId: string
  name: string
  views: number
  visits: number
  clicks: number
  matches: number
  lastSeen: string
}

export interface Reach {
  count: number
  visits: number
  people: number
}

export interface ActionUsage extends Reach {
  target: string
}

export interface JourneyBranch extends Reach {
  step: string
  next: string
}

export interface ActivityReport {
  totals: UsageTotals
  days: DailyUsage[]
  journey: Reach & { branches: JourneyBranch[]; previous: JourneyBranch[] }
  entities: EntityUsage[]
  actions: ActionUsage[]
}

export interface PersonDetail extends ActivityReport {
  actorId: string
  name: string
}

export interface Insights extends ActivityReport {
  conversations: ConversationFacts
  failures: DatasetFailure[]
}

export type ActivityOverview = Pick<Insights, 'totals' | 'days' | 'conversations' | 'failures'>

export type DatasetDomainKind = 'single' | 'sharded'

export interface DatasetDomain {
  id: string
  name: string
  description: string
  kind: DatasetDomainKind
  dataSourceId?: string
  version?: number
  datasetCount: number
  sharding?: DatasetDomainSharding
}

export interface DatasetDomainList {
  items: DatasetDomain[]
  standaloneCount: number
}

export interface DatasetDomainAccess {
  version: number
  grants: DatasourceGrant[]
}

export interface GroupDataChoice {
  id: string
  name: string
}

export interface GroupDatasetChoice extends GroupDataChoice {
  slug: string
  domainName?: string
}

export interface GroupDataAdmission {
  mode: 'all' | 'selected'
  version: number
  datasets: GroupDataChoice[]
  domains: GroupDataChoice[]
}

export interface DatasetCatalogSection<T> {
  domainId: string
  domainName: string
  items: T[]
}

export interface DatasetCatalogPage<T> extends Omit<Paginated<T>, 'items'> {
  sections: DatasetCatalogSection<T>[]
}

interface DatasetMetadata {
  resultMode?: DatasetResultMode
  shardKeys?: string[]
  domainId?: string
  slug: string
  name: string
  description?: string
  defaultLocale?: string
}

export interface DatasetSQLCapability {
  name: string
  signature: string
}

export interface DatasetQueryModel {
  kind: 'column' | 'field' | 'index' | 'literal' | 'call' | 'binary' | 'unary' | 'case' | 'list' | 'definition'
  version?: number
  name?: string
  field?: string
  from?: string
  grain?: string
  zone?: string
  type?: string
  value?: string
  fn?: string
  op?: string
  args?: DatasetQueryModel[]
  distinct?: boolean
  filter?: DatasetQueryModel
  whens?: { cond: DatasetQueryModel; then: DatasetQueryModel }[]
  else?: DatasetQueryModel
  window?: {
    partition?: DatasetQueryModel[]
    order?: DatasetQuerySort[]
    frame?: { start: DatasetQueryBoundary; end: DatasetQueryBoundary }
  }
}

interface DatasetQueryBoundary {
  kind: 'unbounded_preceding' | 'preceding' | 'current_row' | 'following' | 'unbounded_following'
  rows?: number
}

export interface DatasetQuerySort {
  expr: DatasetQueryModel
  desc?: boolean
  nulls?: 'first' | 'last'
}

export interface DatasetQuerySelect {
  expr: DatasetQueryModel
  key: string
}

/** The structured single-dataset query accepted by the dashboard panel endpoints. */
export interface DatasetPanelQuestion {
  definitionFilters?: DatasetDefinitionRef[]
  expandArrays?: string[]
  select: DatasetQuerySelect[]
  group?: number[]
  groupKeys?: DatasetQueryModel[]
  groupSets?: DatasetQueryModel[][]
  where?: DatasetQueryModel[]
  having?: DatasetQueryModel[]
  order?: DatasetQuerySort[]
  distinct?: boolean
  limit?: number
  limitZero?: boolean
  offset?: number
}

export interface Dataset extends DatasetMetadata {
  domainName?: string
  id: string
  dataSourceId: string
  shardRoute?: DatasetShardRoute
  routed?: boolean
  catalog?: string
  /** The rows of a table dataset, row-major and aligned to `columns`; empty for the other kinds. */
  rows?: unknown[][]
  /** How it reached the reader: granted to them as themselves, or to a group they are in. */
  grantedToMe?: boolean
  grantedToGroup?: boolean
  canQuery?: boolean
  kind: DatasetKind
  schema: string
  table: string
  statement: string
  description: string
  /**
   * The language the columns' display names are written in, and what a reader whose own language
   * has none falls back to.
   */
  defaultLocale: string
  enabled: boolean
  restricted: boolean
  /**
   * This dataset's own bounds: how long one statement may run, and how long an answer may be reused
   * before the source is asked again. Absent means the platform's default.
   */
  queryTimeoutSeconds?: number | null
  answerTtlSeconds?: number | null
  /** Seconds an answer may be served before a refresh is started behind it. Absent means never. */
  refreshSeconds?: number | null
  createdBy?: string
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

export type WorkbenchDataset = Omit<Dataset,
  'dataSourceId' | 'dataSourceName' | 'dataSourceSlug' | 'catalog' | 'schema' | 'table' | 'statement' | 'rows' | 'shardRoute'>

/** What a dataset returns when it is looked at: columns, the first rows, and whether more existed. */
export interface DatasetPreview {
  columns: string[]
  rows: unknown[][]
  rowCount: number
  truncated: boolean
  elapsedMs: number
}

/** One status read from a temporary dataset query. */
export type DatasetQueryState =
  | { status: 'queued' | 'running'; answer?: never; error?: never }
  | { status: 'succeeded'; answer: DatasetPreview; error?: never }
  | { status: 'failed' | 'timed_out' | 'interrupted'; answer?: never; error: SQLRunError }

/**
 * Bytes put away under an id, and what the caller said about them.
 *
 * Named `StoredObject` because `Object` is the language's. The body is not here: a listing is read
 * without the bodies, and a reader that wants one asks for it by id.
 */
export interface StoredObject {
  id: string
  ownerId: string
  /** The space it was put in, empty for a personal one. It decides who else may read it. */
  groupId?: string
  /** What produced it, in the words of whoever put it there. */
  kind: string
  contentType: string
  /**
   * Where it sits: the prefix the caller wrote with the name generated for this row on the end —
   * `document/<id>/revenue/<name>` — empty for bytes addressed by their id alone. A reader asks for
   * any leading part of it and gets everything under that, newest first.
   */
  prefix?: string
  /** The rest of what it is: the dimensions a single path cannot order by. */
  meta?: Record<string, string>
  /** What the body costs, in bytes. */
  size: number
  createdAt: string
}

export interface DatasetAnswer extends DatasetPreview {
  /** The statement the engine ran, as it received it: an answer nobody can read the SQL of is an
   *  answer nobody can check. */
  sql?: string
  /** The dataset it was asked of, by slug. */
  source?: string
  queryId?: string
  /** When these numbers were read, which is not now when they came from an earlier read. */
  computedAt?: string
  /** Whether the numbers were reused rather than read again. */
  cached?: boolean
}

export interface DatasetPayload extends Omit<DatasetMetadata, 'shardKeys'> {
  dataSourceId: string
  catalog?: string
  kind: DatasetKind
  schema?: string
  table?: string
  statement?: string
  /** The rows of a table dataset; the other kinds keep theirs in the engine. */
  rows?: unknown[][]
  enabled?: boolean
  restricted?: boolean
  /** Zero or left out means no override: the platform's own wall clock and lifetime. */
  queryTimeoutSeconds?: number
  answerTtlSeconds?: number
  refreshSeconds?: number
  columns: DatasetColumn[]
  measures: DatasetMeasure[]
}

/** One column as a question author sees it: what it may be used for, and what it is called. */
export interface DatasetColumnShape {
  name: string
  type: string
  nativeType?: string
  format?: Record<string, unknown>
  fields?: DatasetColumnShape[]
  element?: DatasetColumnShape
  key?: DatasetColumnShape
  value?: DatasetColumnShape
  keys?: boolean
  expression?: string
  show: boolean
  filter: boolean
  aggregate: boolean
  time: boolean
  description?: string
  descriptions?: Record<string, string>
  labels?: Record<string, string>
  tags?: string[]
}

/** A measure as a question author sees it. */
export interface DatasetMeasureShape {
  name: string
  expression?: string
  description?: string
  descriptions?: Record<string, string>
  labels?: Record<string, string>
  tags?: string[]
}

export interface DatasetDefinitionRef {
  name: string
  version?: number
}

export interface MetricRequirements {
  mode: 'all' | 'any'
  conditions: string[]
}

export interface DatasetDefinitionMetadata {
  requires?: MetricRequirements
  name: string
  kind: 'metric' | 'filter'
  labels?: Record<string, string>
  description: string
  expression: string
}

export interface DatasetDefinition extends DatasetDefinitionMetadata {
  version: number
}

/**
 * A dataset without its rows' location: the columns by the name a question writes, and the display
 * name each carries. It is what a panel's field list reads before it knows what to offer.
 */
export interface DatasetShape extends DatasetMetadata {
  shardFanout?: boolean
  mapLookup?: boolean
  defaultLocale: string
  columns: DatasetColumnShape[]
  measures: DatasetMeasureShape[]
  dataDefinitions?: DatasetDefinitionMetadata[]
}

export interface ConnectorInput {
  category: 'im'
  kind: 'wecom' | 'wecom_webhook' | 'custom_webhook'
  name: string
  enabled: boolean
  im: IMConnectorSettings
  secret: string
  webhookUrl: string
  headers?: Record<string, string>
}

export interface IMConnectorSettings {
  botId: string
}

export interface ConnectorDestination {
  chatType: 'single' | 'group'
  chatId: string
  lastSeenAt: string
}

export interface WeComDebugSession {
  id: string
  status: 'waiting' | 'active' | 'expired' | 'revoked'
  command?: string
  chatType?: 'single' | 'group'
  chatId?: string
  includeHistory: boolean
  durationMinutes: number
  challengeExpiresAt: string
  authorizedAt?: string
  expiresAt?: string
  next?: string
  items?: {
    id: string
    receivedAt: string
    messageId?: string
    senderId?: string
    input?: string
    requestId?: string
    streamId?: string
    turnId?: string
    turnStatus?: string
    errorCode?: string
    events?: { at: string; stage: string; outcome: string; elapsedMs?: number; bytes?: number; vendorCode?: number }[]
    messages?: { role: 'user' | 'assistant' | 'reply'; content: string; createdAt?: string }[]
  }[]
}

export interface Connector {
  id: string
  groupId?: string
  ownerId: string
  category: 'im'
  kind: ConnectorInput['kind']
  name: string
  enabled: boolean
  status: 'disconnected' | 'connecting' | 'connected' | 'ready' | 'error' | 'invalid_credentials' | 'replaced'
  lastError: string
  createdAt: string
  updatedAt: string
  im?: IMConnectorSettings & { secretHint: string }
}

export type ExternalToolKind = 'openapi' | 'mcp'
export type ExternalToolAuthMode = 'none' | 'basic' | 'bearer' | 'oauth' | 'mtls' | 'workload'

export interface ExternalToolAuth {
  mode: ExternalToolAuthMode
  username?: string
  authorizationUrl?: string
  tokenUrl?: string
  issuer?: string
  resource?: string
  clientId?: string
  clientAuthMethod?: string
  scopes?: string[]
  workloadIdentity?: string
}

export interface ExternalToolCredential {
  password?: string
  token?: string
  clientSecret?: string
  certificate?: string
  privateKey?: string
  caCertificate?: string
}

export interface ExternalToolOperation {
  id: string
  name: string
  toolName: string
  description: string
  method?: string
  path?: string
  enabled: boolean
  interactiveOnly: boolean
  supported?: boolean
}

export interface ExternalToolConnection {
  id: string
  name: string
  kind: ExternalToolKind
  endpoint: string
  auth: ExternalToolAuth
  hasCredential: boolean
  hasSpec?: boolean
  version: number
  operations?: ExternalToolOperation[]
  callbackUrl?: string
}

export interface ExternalToolConnectionInput {
  name: string
  kind: ExternalToolKind
  endpoint: string
  auth: ExternalToolAuth
  spec?: string
  credential?: ExternalToolCredential
  version?: number
}

export interface ExternalToolCatalogItem {
  name: string
  toolName: string
  description: string
  connectionName: string
  interactiveOnly: boolean
}

export interface ExternalToolAuthorization {
  id: string
  name: string
  groupId?: string | null
  updatedAt?: string
}

export type ChannelOwnerType = 'agent' | 'conversation'
export type ChannelKind = 'schedule' | 'webhook' | 'wecom' | 'send'
export type ChannelContext = 'fresh' | 'external' | 'continuous'
export interface ChannelSchedule {
  mode: 'cron' | 'once'
  cron?: string
  runAt?: string
  timezone: string
}
export interface ChannelBindingInput {
  name: string
  enabled: boolean
  ownerType: ChannelOwnerType
  ownerId: string
  kind: ChannelKind
  connectionId?: string
  schedule?: ChannelSchedule
  condition?: { field: string; equals: unknown }
  input?: string
  instructions?: string
  context?: ChannelContext
  outboundEnabled?: boolean
  replyMode?: 'off' | 'tool' | 'assistant'
  outboundInstructions?: string
  recipient?: Pick<ConnectorDestination, 'chatType' | 'chatId'>
}
export interface ChannelBinding extends ChannelBindingInput {
  id: string
  groupId?: string
  schema?: Record<string, unknown>
  ownerName?: string
  ownerNames?: Record<string, string>
  ownerGroupId?: string
  nextRuns?: string[]
}
export interface OutboundChannelConfiguration {
  bindings: ChannelBinding[]
  inherited?: ChannelBinding[]
  overridden?: ChannelBinding[]
  connections: Connector[]
}
export interface IntegrationEndpoint {
  id: string
  groupId?: string
  name: string
}
export interface ChannelRun {
  deliveryStatus?: string
  sourceRemoved?: boolean
  retryableDeliveryIds?: string[]
  id: string
  bindingId?: string
  name: string
  kind: ChannelKind | 'workbench'
  ownerType?: ChannelOwnerType
  ownerId?: string
  eventId: string
  createdAt: string
  status: string
  turnId?: string
  conversationId?: string
  groupId?: string
  error?: string
  payload?: unknown
  input?: string
  output?: string
  toolCalls?: ConversationTool[]
  channelTools?: { name: string; description: string; parameters: unknown; destinationNames?: Record<string, string> }[]
  test?: boolean
  canRetry?: boolean
  deliveryRetries?: ChannelDeliveryRetry[]
}
export interface ChannelDeliveryRetry {
  toolCallId: string
  status: string
  error?: string
  createdAt: string
  finishedAt?: string
}
export interface IntegrationIndex {
  bindings: ChannelBinding[]
  endpoints: IntegrationEndpoint[]
  runs: ChannelRun[]
  occupiedInboundConnectionIds?: string[]
}

/** One field of a change in the audit trail, before and after, as they were. */
export interface AuditChange {
  field: string
  before?: unknown
  after?: unknown
}

/** One line of who changed what: a dataset's definition, a datasource's connection, either's grants. */
export interface AuditEvent {
  id: string
  at: string
  actorId?: string
  actorName: string
  entityType: 'dataset' | 'datasource' | 'dataset_domain' | 'group' | 'agent'
  entityId?: string
  entityName: string
  action: 'create' | 'update' | 'delete' | 'grants'
  changes?: AuditChange[]
  requestId?: string
  source?: string
}

/** One statement the platform ran, as the query trail records it. */
export interface QueryRecord {
  id: string
  dataSourceId: string
  dataSourceSlug?: string
  datasetId?: string
  datasetSlug?: string
  datasetSlugs?: string[]
  actorId?: string
  /** Who ran it, as a name. Absent when the account is gone; the id stays either way. */
  actorName?: string
  conversationId?: string
  source: string
  statement: string
  status: 'running' | 'ok' | 'failed' | 'cancelled'
  error?: string
  rowCount: number
  truncated: boolean
  elapsedMs: number
  createdAt: string
  finishedAt?: string
}
/** A dashboard filter for a structured query or a period bound for SQL comparison. */
export interface QueryFilter {
  /** A column the statement can see, optionally qualified by the name its source is written under. */
  field: string
  /**
   * `contains` is what a reader is doing; `like` is what the database is written with, and the
   * server is where that difference is already known.
   */
  op: 'eq' | 'ne' | 'in' | 'not_in' | 'contains' | 'not_contains' | 'gte' | 'gt' | 'lte' | 'lt' | 'range' | 'weekday'
  /** Always strings: a value is what the column holds, and the literal is written from its type. */
  values: string[]
}

/** What a panel draws: one kind of picture, and the columns of the answer each of its slots reads. */
export type DashboardKind =
  | 'table'
  | 'number'
  | 'line'
  | 'bar'
  | 'area'
  | 'pie'
  | 'sunburst'
  | 'funnel'
  | 'radar'
  | 'heatmap'
  | 'pivot'
  | 'waterfall'
  | 'sankey'
  | 'boxplot'
  | 'gauge'
  | 'scatter'
  | 'histogram'
  | 'divergingBar'
  | 'text'

/** A colour by what it means, never by its value: each meaning has a light and a dark rendering. */
export type PanelTone = 'accent' | 'success' | 'warning' | 'danger' | 'muted'

/** How a table is drawn. Every field is optional and absent is how tables were drawn before. */
export interface PanelTableStyle {
  density?: 'compact' | 'comfortable'
  zebra?: boolean
  borders?: 'rows' | 'grid' | 'none'
  header?: 'muted' | 'plain'
  /** A fill of the author's own behind the header row; absent is the muted or plain style. */
  headerFill?: string
  empty?: 'blank' | 'dash'
  align?: 'auto' | 'left'
}

/** How one column of the answer writes its numbers down. Overrides the panel's own format. */
export interface PanelFieldFormat {
  unit?: 'none' | 'short' | 'currency' | 'percent' | 'bytes' | 'duration' | 'scientific'
  currency?: string
  bytesMode?: 'binary' | 'decimal'
  decimals?: number
  prefix?: string
  suffix?: string
  /** `ratio` reads 0.25 as 25%; `value` (the default) prints 0.25%. */
  percentScale?: 'value' | 'ratio'
  /** Where this column sits in its cell; a column's own choice wins over the table's. */
  align?: 'left' | 'center' | 'right'
  /** `plus` writes a leading + on a positive number; the default leaves it bare. */
  sign?: 'auto' | 'plus'
  /** What a zero reads as: the digit, a dash, or nothing. */
  zero?: 'zero' | 'dash' | 'blank'
  /** How a negative number is written: a minus sign, or the accounting parentheses. */
  negative?: 'minus' | 'parentheses'
}

/** A card's title bar: the fill behind it and the ink on it. Absent is the page's own surface. */
export interface PanelHeaderStyle {
  fill?: string
  text?: string
}

/** How a text panel is written: its surface, ink, size and placement. */
export interface PanelTextStyle {
  fill?: string
  color?: string
  size?: number
  weight?: 'normal' | 'medium' | 'bold'
  align?: 'left' | 'center' | 'right'
}

export type ConditionalIcon = 'up' | 'down' | 'flat' | 'warn' | 'ok'

/** One icon rule: the first rule a value meets decides its icon. */
export interface ConditionalIconRule {
  op: 'eq' | 'ne' | 'gt' | 'gte' | 'lt' | 'lte'
  value: string
  icon: ConditionalIcon
  tone?: PanelTone
  /** A colour of the author's own, used only where it stays readable on the page. */
  color?: string
}

/** A rule that makes one column's values visible at a glance. One rule per column. */
export interface PanelConditional {
  field: string
  mode: 'bar' | 'scale' | 'icons' | 'sign'
  tone?: PanelTone
  color?: string
  /** Scale ends. Absent is the column's own smallest and largest value. */
  min?: string
  max?: string
  from?: PanelTone
  to?: PanelTone
  fromColor?: string
  toColor?: string
  rules?: ConditionalIconRule[]
  /** Sign mode: what a positive and a negative value are written in. */
  positiveTone?: PanelTone
  positiveColor?: string
  negativeTone?: PanelTone
  negativeColor?: string
  /** Sign mode: a positive value also carries a leading +. */
  plus?: boolean
}

/** A line across a cartesian chart: a fixed value, or the average of what is drawn. */
export interface PanelReference {
  kind: 'const' | 'avg'
  value?: string
  label?: string
  axis?: 'left' | 'right'
  tone?: PanelTone
}

/** A row under a table summing up what it shows. */
export interface PanelTotals {
  fn: 'sum' | 'avg' | 'count'
  /** The columns the row sums up. Absent is every numeric column. */
  columns?: string[]
  /** The columns that also show each row's share of their sum. */
  shares?: string[]
}

/** Which way a change is good: rising revenue is good news, rising cost is not. */
export type CompareGood = 'up' | 'down' | 'neutral'

/** The automatic baseline is the previous bucket or the preceding window. */
export interface CompareOffset {
  unit: 'day' | 'week' | 'month' | 'quarter' | 'year'
  count: number
}

/**
 * Year on year and period on period, computed by the server from the panel's own question over the
 * period before. Nothing has to be stored for it.
 */
export interface PanelCompare {
  /** The column the period is read on: a dataset column, or a column of a statement's answer. */
  timeField: string
  /** The size of one bucket, for a statement grouped by its time column. */
  grain?: string
  kinds: ('yoy' | 'previous')[]
  offset?: CompareOffset
  /** Default uses percentage points for rates and relative change for other values. */
  display?: 'auto' | 'relative' | 'difference' | 'baseline'
  decimals?: number
  showLines?: boolean
  metrics: { key: string; good: CompareGood }[]
}

/** The comparison window a panel sends with an ask: what to compare, on which time key. */
export interface PanelCompareQuery {
  timeField: string
  timeKey?: string
  grain?: string
  keys?: string[]
  kinds: ('yoy' | 'previous')[]
  offset?: CompareOffset
}

export interface DashboardViz {
  kind: DashboardKind
  x?: string
  y?: string
  /** The levels below `x`: what a hierarchy is made of. */
  path?: string[]
  /** A second dimension a bar is cut by. */
  split?: string
  stack?: 'grouped' | 'stacked' | 'percent'
  series?: { key: string; type: 'bar' | 'line'; axis?: 'left' | 'right' }[]
  style?: PanelTableStyle
  fields?: Record<string, PanelFieldFormat>
  conditional?: PanelConditional[]
  reference?: PanelReference[]
  totals?: PanelTotals
  /** How many bins a histogram cuts its values into. */
  bins?: number
  compare?: PanelCompare
  /** Write each bar's number on the bar. Absent is the picture without them. */
  showValues?: boolean
  /** The title bar's own colours, when the author gave it any. */
  header?: PanelHeaderStyle
  /** A text panel's body. `kind: 'text'` carries no dataset and no query. */
  text?: string
  textStyle?: PanelTextStyle
}

/** What the server answers for a panel compared with earlier periods. */
export interface PanelCompareAnswer {
  current: DatasetAnswer
  periods?: Record<string, { from: string; to: string; fromExclusive?: boolean; toInclusive?: boolean }>
  /** Per kind, the earlier period's row lined up with each current row, or null. */
  previous?: Record<string, (unknown[] | null)[]>
  unavailable?: 'time' | 'range' | 'kind' | 'offset' | 'limit'
}

export interface DashboardPrometheusQuery {
  id: string
  expression: string
  legend?: string
}

export interface DashboardPrometheusSource {
  connectionId: string
  /** The initial beta format, accepted when reading existing boards. */
  expression?: string
  queries?: DashboardPrometheusQuery[]
  rangeSeconds: number
  stepSeconds?: number
  mode?: 'instant' | 'range'
}

/** A dashboard chart backed by a dataset or Prometheus, or a text panel. */
export interface DashboardPanel {
  id: string
  x: number
  y: number
  w: number
  h: number
  /** The dataset of a standalone chart. Grouped charts inherit their group's dataset. */
  dataset?: string
  question?: DatasetPanelQuestion
  prometheus?: DashboardPrometheusSource
  /** The collapsible section this panel belongs to; absent is ungrouped. */
  section?: string
  viz: DashboardViz
  title?: string | Record<string, string>
  labels?: Record<string, string | Record<string, string>>
  /** How this panel writes its numbers down: shortening, unit and decimals. */
  format?: {
    unit?: 'none' | 'short' | 'currency' | 'percent' | 'bytes' | 'duration' | 'scientific'
    currency?: string
    bytesMode?: 'binary' | 'decimal'
    decimals?: number
  }
  /** The language a label with no match of the reader's own falls back to. */
  defaultLocale?: string
  /** Fixed conditions applied to this panel along with any group filters. */
  filters?: PanelFilter[]
  /** The IANA zone the panel's dimension buckets and time filters are read in. */
  timezone?: string
}

export interface DatasetPanelRequest {
  dataset?: string
  question?: DatasetPanelQuestion
  filters?: PanelFilter[]
  timezone?: string
}

// Generic SQL charts in documents and Agent responses can compare periods.
export interface SQLPanelCompareRequest {
  sql: string
  timezone?: string
  domainId?: string
}

/** A condition a panel carries itself: one country, one channel, one slice of a warehouse. */
export interface PanelFilter {
  /** A filterable column or a path selecting a declared Struct or Map leaf. */
  field: string
  /**
   * `range` reads two values, a start and an end: it is what a moment is asked about. `contains` is
   * what a reader means; how the database spells it (`LIKE '%…%'`) is the server's business, which is
   * why `like` is not one of these.
   */
  op: 'eq' | 'ne' | 'in' | 'not_in' | 'gt' | 'gte' | 'lt' | 'lte' | 'range' | 'last' | 'contains' | 'not_contains' | 'has_element' | 'weekday'
  /** Always strings: the value is what the column holds, and the literal is written from its type. */
  values: string[]
}

/** What a filter compares with. The kind decides the control; the op decides the comparison. */
export type FilterOp = 'in' | 'not_in' | 'eq' | 'ne' | 'gt' | 'gte' | 'lt' | 'lte' | 'contains' | 'range'

/**
 * One slot of a dashboard's state: a column it may narrow, and the control that collects a value.
 *
 * The value itself is not here — it lives in the address, so a dashboard with its filters set is a link
 * somebody can send, and nothing on the page holds state the link does not.
 */
export interface DashboardFilter {
  id: string
  name?: string | Record<string, string>
  /** A filterable field of the panel group’s dataset. */
  slot: { field: string }
  /** The date control uses the field's date, time or timestamp precision. */
  kind: 'enum' | 'date' | 'text' | 'number'
  /** How it compares. Empty is the kind's default: `in` for a list, `contains` for text. */
  op?: FilterOp
  /** ISO weekdays included by a date filter. Monday is 1, Sunday is 7. */
  weekdays?: string[]
  /** The rule the dashboard opens with when the address carries no value — `last7d`, or a fixed value. */
  default?: string | string[]
}

export interface DashboardSection {
  id: string
  title: string
  dataset: string
  filters?: DashboardFilter[]
  /** Workspace conditions shared by the data panels in this group. */
  definitionFilters?: DatasetDefinitionRef[]
  collapsed?: boolean
  /** Where the section sits, fixed when its first panel arrives; absent is derived from members. */
  y?: number
}

export interface DashboardBody {
  grid: { columns: number; rowHeight: number; gap: number }
  panels: DashboardPanel[]
  /** Named collapsible groups of panels. A panel names its section by id; absent is ungrouped. */
  sections?: DashboardSection[]
  /** The palette the board's series are drawn in. Absent is the platform's own. */
  theme?: DashboardTheme
}

export type DashboardPalette = 'default' | 'warm' | 'cool' | 'mono'

export interface DashboardTheme {
  palette?: DashboardPalette
}

export interface DashboardSummary {
  /** The folder it is in, or nothing for one at the top. */
  folderId?: string | null
  id: string
  slug: string
  name: string
  description: string
  groupId?: string | null
  panelCount: number
  version: number
  createdBy: string
  updatedAt: string
  published?: boolean
}

export interface Dashboard {
  id: string
  slug: string
  name: string
  description: string
  groupId?: string | null
  body: DashboardBody
  version: number
  createdBy: string
  createdAt: string
  updatedAt: string
  published?: boolean
  canEdit?: boolean
}

export interface DashboardDraft {
  dashboardId: string
  name: string
  description: string
  body: DashboardBody
  version: number
  baseVersion: number
  updatedAt: string
}

export interface DashboardVersionSummary extends AssetVersionSummary {
  name: string
}

export interface DashboardVersion extends DashboardVersionSummary {
  description: string
  body: DashboardBody
}

/**
 * A folder dashboards are put in. Folders nest; dashboards do not — a dashboard points at one folder
 * and that is the whole of its place in the tree.
 */
export interface DashboardFolder {
  id: string
  name: string
  parentId?: string | null
  groupId?: string | null
  createdBy: string
  position: number
  createdAt: string
  updatedAt: string
}
