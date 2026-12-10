import { ADMIN_API, WORKBENCH_API } from './apiPaths'
import type {
  Agent,
  AgentHandbookSettings,
  AgentDataScope,
  AgentGrant,
  DatasetDomain,
  DatasetDomainAccess,
  DatasetDomainKind,
  DatasetDomainList,
  DatasetDomainSharding,
  DatasetCatalogPage,
  WorkbenchDataset,
  Insights,
  PersonDetail,
  SessionStep,
  SessionUsage,
  AuditEvent,
  AgentPayload,
  AgentShareTargets,
  AuthConfig,
  AssetVersionPage,
  Brief,
  BriefSummary,
  BriefInput,
  BriefImportInput,
  BriefImportResult,
  ContentLanguageReview,
  ContentLanguageSetting,
  EffectiveHandbookDefaults,
  Dashboard,
  DashboardBody,
  DashboardDraft,
  DashboardFolder,
  DashboardSummary,
  DashboardVersion,
  DashboardVersionSummary,
  CreateDataSourcePayload,
  CreateGroupPayload,
  CreateProviderPayload,
  PrometheusConnection,
  PrometheusConnectionInput,
  PrometheusConnectionRef,
  PrometheusAgentPatterns,
  PrometheusWorkspacePatterns,
  PrometheusMetrics,
  PrometheusResult,
  PrometheusRunInput,
  CreateRolePayload,
  CreateUserPayload,
  DataSource,
  DataSourceProbe,
  DataSourceTable,
  Document,
  DocumentDraft,
  DocumentFormat,
  DocumentNode,
  DocumentLibraryEntry,
  DocumentPayload,
  DocumentVersion,
  DocumentVersionSummary,
  Dataset,
  DatasetShape,
  DatasetPanelRequest,
  SQLPanelCompareRequest,
  QueryFilter,
  DatasetSQLCapability,
  DatasetDefinition,
  DatasetColumn,
  DatasetKind,
  DatasetPreview,
  DatasetQueryState,
  DatasetAnswer,
  PanelCompareAnswer,
  PanelCompareQuery,
  SQLRun,
  SQLRunInput,
  SQLRunPolicy,
  SQLResultPage,
  DatasetPayload,
  DatasetShardCoordinate,
  DatasetShardRoute,
  DatasourceGrant,
  Dialect,
  Group,
  GroupHandbookSettings,
  GroupDataAdmission,
  GroupDataChoice,
  GroupDatasetChoice,
  GroupListQuery,
  HealthInfo,
  HandbookDefaults,
  HandbookOverrides,
  Memory,
  Note,
  Overview,
  Paginated,
  QueryRecord,
  ChatMessage,
  Conversation,
  ConversationSnapshot,
  ConversationTurn,
  CreateConversationPayload,
  ProbeResult,
  Connector,
  ConnectorInput,
  ConnectorDestination,
  ExternalToolConnection,
  ExternalToolConnectionInput,
  ExternalToolCatalogItem,
  ExternalToolAuthorization,
  WeComDebugSession,
  ChannelBinding,
  ChannelBindingInput,
  ChannelDeliveryRetry,
  ChannelRun,
  ChannelSchedule,
  IntegrationEndpoint,
  IntegrationIndex,
  OutboundChannelConfiguration,
  Preset,
  PresetKind,
  PresetAssembly,
  PresetPayload,
  Provider,
  ProviderKind,
  RemoteModel,
  Permission,
  RoleInfo,
  StoredObject,
  TestDataSourcePayload,
  TitleModel,
  ToolInfo,
  UpdateDataSourcePayload,
  UpdateGroupPayload,
  GroupMemberRole,
  SharedConversation,
  ConversationShareSummary,
  GroupMember,
  UpdateProviderPayload,
  UpdateRolePayload,
  UpdateUserPayload,
  User,
  UserListQuery,
} from '../types'

/**
 * What a page sends when it saves a dashboard. `expectedVersion` is the version it was reading: a save
 * that names an older one is refused rather than quietly overwriting somebody else's layout.
 */
export interface DashboardInput {
  name: string
  description: string
  /** Where it lands when it is made; an update never moves it. */
  folderId?: string | null
  groupId?: string | null
  body: DashboardBody
  expectedVersion?: number
}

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

// `object` rather than a record: a caller with its own parameter type — a page, a filter — should be
// able to hand it over without widening it first. An empty value is kept: a space is named by the
// value it holds, and "somebody's own" is spelled as nothing at all, so dropping it would turn one
// space into every space. A parameter nobody set is `undefined`, which is the one that is dropped.
function toQuery(params?: object): string {
  if (!params) return ''
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null) continue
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

// One way to read a response: 204 is nothing, a failed status becomes an ApiError carrying the
// server's envelope, and everything else is the JSON that was sent. Shared by the plain calls and by
// the conditional one, so a new error shape reaches both.
async function parsed<T>(response: Response): Promise<T> {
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

async function requestJson<T>(base: string, path: string, init: RequestInit = {}): Promise<T> {
  const generation = readerGeneration
  const headers = new Headers(init.headers)
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  if (!headers.has('Accept-Language')) {
    headers.set('Accept-Language', acceptLanguage())
  }

  const response = await fetch(`${base}${path}`, {
    ...init,
    headers,
    credentials: 'include',
  })
  const value = await parsed<T>(response)
  if (path !== '/auth/config' && generation !== readerGeneration) throw new DOMException('The reader changed during this request.', 'AbortError')
  return value
}

// What the metadata endpoint answers with: everything a page is except the words.
type DocumentWire = Omit<Document, 'body'>
type DraftWire = Omit<DocumentDraft, 'body'>

interface Held<T> {
  etag: string
  value: T
}

interface HeldBody {
  sha: string
  text: string
}

// A page is three resources, and this tab keeps one copy of each: the metadata with the validator it
// arrived with, and the two texts with the digest that said which text they are.
//
// A conditional request is standard HTTP, but only per resource — "unchanged" is a claim about one
// representation. That is the whole reason the text is a resource of its own: while the two shared a
// response, the only thing a validator could answer for was the pair.
const heldMeta = new Map<string, Held<{ document: DocumentWire; draft: DraftWire | null }>>()
const heldText = new Map<string, { document: HeldBody; draft?: HeldBody }>()
let readerGeneration = 0

export function resetReaderCache(): void {
  readerGeneration++
  heldMeta.clear()
  heldText.clear()
}

async function metadataOf(ref: string): Promise<{ document: DocumentWire; draft: DraftWire | null }> {
  const generation = readerGeneration
  const path = `/documents/${encodeURIComponent(ref)}`
  const prior = heldMeta.get(ref)
  const headers = new Headers({ 'Accept-Language': acceptLanguage() })
  if (prior) headers.set('If-None-Match', prior.etag)

  const response = await fetch(`${WORKBENCH_API}${path}`, { credentials: 'include', headers })
  if (generation !== readerGeneration) throw new DOMException('The reader changed during this request.', 'AbortError')
  // The one thing this call does that a plain request cannot: 304 is not an error, it is the answer
  // "nothing changed", and the copy that came with the validator is what it means.
  if (response.status === 304 && prior) return prior.value

  const value = await parsed<{ document: DocumentWire; draft: DraftWire | null }>(response)
  const etag = response.headers.get('ETag')
  if (generation === readerGeneration) {
    if (etag) heldMeta.set(ref, { etag, value })
    else heldMeta.delete(ref)
  }
  return value
}

// The text, asked for only when its digest moved. No `If-None-Match` and no browser cache: the
// digest is the decision, and a conditional request sent for a text this tab does not hold would ask
// the server to withhold the very thing being fetched.
async function bodyOf(path: string, sha: string, prior: HeldBody | undefined): Promise<string> {
  if (prior && prior.sha === sha) return prior.text
  const response = await fetch(`${WORKBENCH_API}${path}/body`, {
    credentials: 'include',
    cache: 'no-store',
  })
  // A draft can be deleted between the metadata that said it existed and this request. That is a
  // race, not a failure; the next poll a few seconds later will say so on its own.
  if (response.status === 404) return prior?.text ?? ''
  if (!response.ok) {
    throw new ApiError(response.status, {
      code: 'body_unavailable',
      message: `Could not read the page's text (status ${response.status}).`,
    })
  }
  return response.text()
}

async function getDocument(ref: string): Promise<{ document: Document; draft: DocumentDraft | null }> {
  const generation = readerGeneration
  const meta = await metadataOf(ref)
  const prior = heldText.get(ref)
  const path = `/documents/${encodeURIComponent(ref)}`

  // One request for the poll, and a text request only when its digest moved — in parallel when both
  // did, which is what happens on the first open.
  const [documentBody, draftBody] = await Promise.all([
    bodyOf(path, meta.document.bodySha256, prior?.document),
    meta.draft ? bodyOf(`${path}/draft`, meta.draft.bodySha256, prior?.draft) : Promise.resolve(''),
  ])

  if (generation !== readerGeneration) throw new DOMException('The reader changed during this request.', 'AbortError')
  heldText.set(ref, {
    document: { sha: meta.document.bodySha256, text: documentBody },
    draft: meta.draft ? { sha: meta.draft.bodySha256, text: draftBody } : undefined,
  })

  return {
    document: { ...meta.document, body: documentBody },
    draft: meta.draft ? { ...meta.draft, body: draftBody } : null,
  }
}

// A write answers with the row it wrote, digest included, so the poll after it does not ask for the
// text this tab has just sent.
function rememberText(ref: string, which: 'document' | 'draft', sha: string, text: string): void {
  const held = heldText.get(ref)
  if (!held) return
  if (which === 'document') {
    held.document = { sha, text }
    return
  }
  held.draft = { sha, text }
}

// A write also invalidates the metadata this tab holds: the next poll must not be answered from a
// copy that predates it.
function forgetMeta(ref: string): void {
  heldMeta.delete(ref)
}

function requestFor(base: string) {
  return <T>(path: string, init?: RequestInit) => requestJson<T>(base, path, init)
}

const adminRequest = requestFor(ADMIN_API)
const workbenchRequest = requestFor(WORKBENCH_API)

function datasetDefinitionsPath(groupId: string, datasetId: string) {
  const prefix = groupId ? `/groups/${encodeURIComponent(groupId)}` : ''
  return `${prefix}/datasets/${encodeURIComponent(datasetId)}/definitions`
}

type DatasetCatalogQuery = { domainId?: string; home?: string; group?: string; q?: string; dataSourceId?: string; page?: number; pageSize?: number }

function sharedEndpoints<DatasetView>(request: typeof adminRequest) {
  return {
    // Which door this deployment shows. Public: the login page asks before anyone
    // is signed in.
    authConfig: () => request<AuthConfig>('/auth/config'),

    // The standalone door. The session comes back as a cookie the API sets, so
    // nothing here keeps a token: the browser already has it and scripts cannot
    // read it.
    // The cached copies belong to one reader, so the moment the reader changes they stop being true.
    login: async (identifier: string, password: string) => {
      const signed = await request<{ user: User }>('/auth/login', {
        method: 'POST',
        body: JSON.stringify({ identifier, password }),
      })
      resetReaderCache()
      return signed
    },

    logout: async () => {
      await request<void>('/auth/logout', { method: 'POST' })
      resetReaderCache()
    },

    changePassword: (currentPassword: string, newPassword: string) =>
      request<void>('/auth/me/password', {
        method: 'PATCH',
        body: JSON.stringify({ currentPassword, newPassword }),
      }),

    updateProfile: (name: string) =>
      request<{ user: User }>('/auth/me', { method: 'PATCH', body: JSON.stringify({ name }) }),

    me: () => request<{ user: User }>('/auth/me'),

    health: () => request<HealthInfo>('/health'),

    listProviders: (query: { q?: string; page?: number; pageSize?: number }) =>
      request<Paginated<Provider>>(`/providers${toQuery({ ...query })}`),

    // A database the platform can reach but does not own: listed and edited here, and probed
    // through the server, which is the only side that ever opens a socket to it.
    listDataSources: (query: { q?: string; page?: number; pageSize?: number }) =>
      request<Paginated<DataSource>>(`/datasources${toQuery({ ...query })}`),

    // The zone names a moment may be declared in, with the offset each one keeps
    // today. Served from the same database the statements resolve against, so a
    // name offered here is one that works.
    timeZones: () => request<{ items: Array<{ name: string; offset: string }> }>('/timezones'),

    // The semantic layer: what a table means rather than where it is. `suggest` asks the source
    // what columns it has, so a form starts filled in rather than typed from memory.
    listDatasets: (query: DatasetCatalogQuery) =>
      request<Paginated<DatasetView>>(`/datasets${toQuery({ ...query, home: query.home ?? query.group, group: undefined })}`),

    listDatasetCatalog: (query: DatasetCatalogQuery) =>
      request<DatasetCatalogPage<DatasetView>>(`/datasets${toQuery({ ...query, home: query.home ?? query.group, group: undefined, groupBy: 'domain' })}`),

    dataset: (id: string, query?: { group?: string; management?: '1' }) => request<{ dataset: DatasetView }>(`/datasets/${encodeURIComponent(id)}${toQuery(query)}`),
    listUsers: (query: UserListQuery) =>
      request<Paginated<User>>(`/users${toQuery({ ...query })}`),

    listGroups: (query: GroupListQuery) =>
      request<Paginated<Group>>(`/groups${toQuery({ ...query })}`),

    createGroup: (payload: CreateGroupPayload) =>
      request<{ group: Group }>('/groups', { method: 'POST', body: JSON.stringify(payload) }),

    updateGroup: (id: string, payload: UpdateGroupPayload) =>
      request<{ group: Group }>(`/groups/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),

    deleteGroup: (id: string, version: number) =>
      request<void>(`/groups/${id}${toQuery({ version })}`, { method: 'DELETE' }),

    groupAccess: (id: string) =>
      request<{ group: Group; canEnter: boolean; canEdit: boolean; canManage: boolean }>(`/groups/${encodeURIComponent(id)}/access`),

    groupMembers: (id: string, query?: { q?: string; page?: number; pageSize?: number }) =>
      request<Paginated<GroupMember>>(`/groups/${id}/members${toQuery(query)}`),

    setGroupMemberRole: (id: string, userId: string, role: GroupMemberRole) =>
      request<void>(`/groups/${id}/members/${userId}`, {
        method: 'PATCH',
        body: JSON.stringify({ role }),
      }),

    addGroupMember: (id: string, userId: string) =>
      request<void>(`/groups/${id}/members`, {
        method: 'POST',
        body: JSON.stringify({ userId }),
      }),

    removeGroupMember: (id: string, userId: string) =>
      request<void>(`/groups/${id}/members/${userId}`, { method: 'DELETE' }),
  }
}

export type AuthAPI = Pick<ReturnType<typeof sharedEndpoints>, 'authConfig' | 'login' | 'logout' | 'me'>

function sqlRunEndpoints(request: typeof adminRequest) {
  return {
    listSQLRuns: (scope: { groupId?: string; dataSourceId?: string; cursor?: string }) =>
      request<{ items: SQLRun[]; nextCursor?: string }>(`/sql/runs${toQuery(scope)}`),
    sqlRun: (id: string) => request<{ run: SQLRun }>(`/sql/runs/${encodeURIComponent(id)}`),
    sqlResult: (id: string, position: number, offset = 0, limit = 100) =>
      request<SQLResultPage>(`/sql/runs/${encodeURIComponent(id)}/results/${position}${toQuery({ offset, limit })}`),
    cancelSQLRun: (id: string) =>
      request<void>(`/sql/runs/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
  }
}

export const adminApi = {
  contentLanguage: () => adminRequest<ContentLanguageSetting>('/settings/content-language'),
  reviewContentLanguage: (locale: string) =>
    adminRequest<ContentLanguageReview>(`/settings/content-language/review${toQuery({ locale })}`),
  setContentLanguage: (setting: ContentLanguageSetting) =>
    adminRequest<ContentLanguageReview & { setting: ContentLanguageSetting }>('/settings/content-language', {
      method: 'PUT', body: JSON.stringify(setting),
    }),
  ...sqlRunEndpoints(adminRequest),
  prometheus: {
    connections: () => adminRequest<{ items: PrometheusConnection[] }>('/prometheus/connections'),
    saveConnection: (input: PrometheusConnectionInput, id?: string) =>
      adminRequest<{ connection: PrometheusConnection }>(`/prometheus/connections${id ? `/${encodeURIComponent(id)}` : ''}`,
        { method: id ? 'PUT' : 'POST', body: JSON.stringify(input) }),
    deleteConnection: (id: string, version: number) =>
      adminRequest<void>(`/prometheus/connections/${encodeURIComponent(id)}${toQuery({ version })}`, { method: 'DELETE' }),
    test: (input: PrometheusConnectionInput, id?: string) =>
      adminRequest<void>(`/prometheus/connections${id ? `/${encodeURIComponent(id)}` : ''}/test`,
        { method: 'POST', body: JSON.stringify(input) }),
    run: (id: string, input: PrometheusRunInput) =>
      adminRequest<{ result: PrometheusResult }>(`/prometheus/connections/${encodeURIComponent(id)}/query`,
        { method: 'POST', body: JSON.stringify(input) }),
  },
  dataSource: (id: string) => adminRequest<{ dataSource: DataSource }>(`/datasources/${encodeURIComponent(id)}`),
  sqlCatalog: <T>(id: string, scope?: { schema?: string; table?: string }) =>
    adminRequest<{ items: T[] }>(`/datasources/${encodeURIComponent(id)}/sql/catalog${toQuery(scope)}`),
  sqlPolicy: (id: string) => adminRequest<{ policy: SQLRunPolicy }>(`/datasources/${encodeURIComponent(id)}/sql/policy`),
  saveSQLPolicy: (id: string, policy: SQLRunPolicy) =>
    adminRequest<{ policy: SQLRunPolicy }>(`/datasources/${encodeURIComponent(id)}/sql/policy`, { method: 'PUT', body: JSON.stringify(policy) }),
  submitSQLRun: (id: string, input: SQLRunInput) =>
    adminRequest<{ run: SQLRun }>(`/datasources/${encodeURIComponent(id)}/sql/runs`, {
      method: 'POST', body: JSON.stringify(input),
    }),
  ...sharedEndpoints<Dataset>(adminRequest),

  listDatasetDomains: () => adminRequest<DatasetDomainList>('/dataset-domains'),

  datasetDomainAccess: (id: string) => adminRequest<DatasetDomainAccess>(`/dataset-domains/${encodeURIComponent(id)}/grants`),

  setDatasetDomainAccess: (id: string, grants: DatasourceGrant[], expectedVersion: number) =>
    adminRequest<DatasetDomainAccess>(`/dataset-domains/${encodeURIComponent(id)}/grants`, {
      method: 'PUT', body: JSON.stringify({ grants, expectedVersion }),
    }),

  createDatasetDomain: (input: { name: string; description: string; kind: DatasetDomainKind; dataSourceId?: string; sharding?: DatasetDomainSharding | null }) =>
    adminRequest<{ domain: DatasetDomain }>('/dataset-domains', { method: 'POST', body: JSON.stringify(input) }),

  updateDatasetDomain: (id: string, input: { name: string; description: string; kind: DatasetDomainKind; dataSourceId?: string; sharding?: DatasetDomainSharding | null; expectedVersion: number }) =>
    adminRequest<{ domain: DatasetDomain }>(`/dataset-domains/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(input) }),

  deleteDatasetDomain: (id: string, version: number) =>
    adminRequest<void>(`/dataset-domains/${encodeURIComponent(id)}${toQuery({ version })}`, { method: 'DELETE' }),


  resetPassword: (id: string, password: string) =>
    adminRequest<void>(`/users/${id}/password`, {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),

  overview: () => adminRequest<Overview>('/overview'),

  roles: () => adminRequest<{ items: RoleInfo[] }>('/roles'),

  createRole: (payload: CreateRolePayload) =>
    adminRequest<{ role: RoleInfo }>('/roles', { method: 'POST', body: JSON.stringify(payload) }),

  updateRole: (key: string, payload: UpdateRolePayload) =>
    adminRequest<{ role: RoleInfo }>(`/roles/${key}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteRole: (key: string, version: number) =>
    adminRequest<void>(`/roles/${key}${toQuery({ version })}`, { method: 'DELETE' }),

  permissions: () => adminRequest<{ items: Permission[] }>('/permissions'),

  rolePermissions: (key: string) => adminRequest<{ items: string[] }>(`/roles/${key}/permissions`),

  setRolePermissions: (key: string, payload: { permissions: string[]; expectedVersion: number }) =>
    adminRequest<{ role: RoleInfo }>(`/roles/${key}/permissions`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  roleMembers: (key: string, query?: { page?: number; pageSize?: number }) =>
    adminRequest<Paginated<User>>(`/roles/${key}/members${toQuery(query ?? { pageSize: 100 })}`),

  createProvider: (payload: CreateProviderPayload) =>
    adminRequest<{ provider: Provider }>('/providers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateProvider: (id: string, payload: UpdateProviderPayload) =>
    adminRequest<{ provider: Provider }>(`/providers/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteProvider: (id: string, version: number) =>
    adminRequest<void>(`/providers/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  discoverProviderModels: (id: string) =>
    adminRequest<{ items: RemoteModel[] }>(`/providers/${id}/models`, { method: 'POST' }),

  discoverDraft: (payload: {
    kind: ProviderKind
    baseUrl: string
    region?: string
    apiKey?: string
    providerId?: string
  }) =>
    adminRequest<{ items: RemoteModel[] }>('/providers/discover', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Which model names conversations. Empty ids are a decision, not an absence:
  // they say titles are not generated.
  titleModel: () => adminRequest<{ model: TitleModel }>('/settings/title-model'),

  saveTitleModel: (payload: TitleModel) =>
    adminRequest<{ model: TitleModel }>('/settings/title-model', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  // What the server can open. The console draws its engine picker from this, so
  // a dialect added server-side shows up without a console change.
  dialects: () => adminRequest<{ items: Dialect[] }>('/datasources/dialects'),

  createDataSource: (payload: CreateDataSourcePayload) =>
    adminRequest<{ dataSource: DataSource }>('/datasources', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateDataSource: (id: string, payload: UpdateDataSourcePayload) =>
    adminRequest<{ dataSource: DataSource }>(`/datasources/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  // The SQL workbench. A statement goes to the connection as it was written, for somebody working out
  // what a query should say — the console's tool, not the workbench's: nothing there offers it.
  debugDataSource: (id: string, payload: { statement: string; maxRows?: number }) =>
    adminRequest<{ result: DatasetAnswer }>(`/datasources/${encodeURIComponent(id)}/query`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteDataSource: (id: string, version: number) =>
    adminRequest<void>(`/datasources/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  testDataSource: (id: string) =>
    adminRequest<DataSourceProbe>(`/datasources/${id}/test`, { method: 'POST' }),

  // Who may query through this connection. PUT is the whole list: a page showing four names and
  // a request saying "these four" is one decision, not four.
  dataSourceGrants: (id: string) =>
    adminRequest<{ grants: DatasourceGrant[] }>(`/datasources/${id}/grants`),

  setDataSourceGrants: (id: string, grants: DatasourceGrant[]) =>
    adminRequest<{ grants: DatasourceGrant[] }>(`/datasources/${id}/grants`, {
      method: 'PUT',
      body: JSON.stringify({ grants }),
    }),
  createDataset: (payload: DatasetPayload) =>
    adminRequest<{ dataset: Dataset }>('/datasets', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // The whole of a dataset: definition and, for a table, its rows. A grid sends what it holds rather
  // than a diff, so a row that disappeared is part of the same edit as the one that was typed.
  updateDataset: (id: string, payload: DatasetPayload & { expectedVersion: number }) =>
    adminRequest<{ dataset: Dataset }>(`/datasets/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteDataset: (id: string, version: number) =>
    adminRequest<void>(`/datasets/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  suggestDatasetColumns: (payload: {
    dataSourceId: string
    catalog?: string
    kind: DatasetKind
    schema?: string
    table?: string
    statement?: string
  }, signal?: AbortSignal) =>
    adminRequest<{ columns: DatasetColumn[] }>('/datasets/suggest', {
      method: 'POST',
      body: JSON.stringify(payload),
      signal,
    }),

  // Runs the dataset before it is saved: the table, or the query as a subquery. Reading the columns
  // proves the SQL parses; this proves it returns what was meant.
  previewDataset: (payload: {
    dataSourceId: string
    catalog?: string
    kind: DatasetKind
    schema?: string
    table?: string
    statement?: string
    limit?: number
  }) =>
    adminRequest<DatasetPreview>('/datasets/preview', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  previewDatasetShardRoute: (payload: { route: DatasetShardRoute; table: string; shardKeys: string[]; keysJSON: string }) =>
    adminRequest<DatasetShardCoordinate>('/datasets/shard-route/preview', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // The trail of changes to datasets and datasources, newest first. The database keeps the last
  // thirty days; older rows are in the archive and are not read from here.
  listAuditEntities: (params: {
    entityType?: string
    entityId?: string
    actorId?: string
    action?: string
    from?: string
    to?: string
    pageSize?: number
    offset?: number
  }) => adminRequest<{ items: AuditEvent[]; total: number }>(`/audit/entities${toQuery(params)}`),

  // Walks the digest chain: whether the audit still says what it said when it was written.
  verifyAudit: () =>
    adminRequest<{ intact: boolean; checked?: number; brokenAt?: number; why?: string }>(
      '/audit/verify',
    ),

  // The other trail: what the platform ran, how long it took and whether it worked. Separate door,
  // separate permission, and a much larger population than the changes above.
  // What people do in the product, and what their conversations did. One window, two sources.
  insights: (params: { from?: string; to?: string }) =>
    adminRequest<Insights>(`/analytics/insights${toQuery(params)}`),

  // Who used it, for the filter; then one person's visits, then one visit's trail.
  people: (params: { from?: string; to?: string }) =>
    adminRequest<{ items: { actorId: string; name: string; views: number }[] }>(
      `/analytics/people${toQuery(params)}`,
    ),
  personDetail: (actorId: string, params: { from?: string; to?: string }) =>
    adminRequest<PersonDetail>(`/analytics/person/${encodeURIComponent(actorId)}${toQuery(params)}`),
  sessions: (params: { entity?: string; actor?: string; from?: string; to?: string }) =>
    adminRequest<{ items: SessionUsage[] }>(`/analytics/sessions${toQuery(params)}`),
  sessionSequence: (sessionId: string) =>
    adminRequest<{ items: SessionStep[] }>(`/analytics/sessions/${encodeURIComponent(sessionId)}`),

  listAuditQueries: (params: {
    datasetId?: string
    dataSourceId?: string
    actorId?: string
    status?: string
    /** A substring of the statement, read literally: "what touched this table" starts with a name. */
    q?: string
    /** The floor on how long a statement took, in milliseconds: what a slow query is asked by. */
    minElapsedMs?: number
    /** The floor on how many rows it returned. */
    minRows?: number
    from?: string
    to?: string
    /** Which column the page is read down, and which way. */
    sort?: string
    dir?: 'asc' | 'desc'
    pageSize?: number
    offset?: number
  }) => adminRequest<{ items: QueryRecord[]; total: number }>(`/audit/queries${toQuery(params)}`),

  dataSourceCatalogs: (slug: string) =>
    adminRequest<{ items: string[] }>(`/datasources/${encodeURIComponent(slug)}/catalogs`),
  dataSourceTables: (slug: string, scope?: { catalog?: string; schema?: string }) =>
    adminRequest<{ items: DataSourceTable[] }>(
      `/datasources/${encodeURIComponent(slug)}/tables${toQuery(scope)}`,
    ),
  dataSourceSchemas: (slug: string, catalog?: string) =>
    adminRequest<{ items: DataSourceTable[] }>(`/datasources/${encodeURIComponent(slug)}/schemas${toQuery({ catalog })}`),

  datasetGrants: (id: string) => adminRequest<{ grants: DatasourceGrant[] }>(`/datasets/${id}/grants`),
  setDatasetGrants: (id: string, grants: DatasourceGrant[]) =>
    adminRequest<{ grants: DatasourceGrant[] }>(`/datasets/${id}/grants`, {
      method: 'PUT',
      body: JSON.stringify({ grants }),
    }),

  // Probes a connection that is not saved yet, so a form can be checked first.
  // An empty password with a dataSourceId reuses the stored one.
  testDataSourceDraft: (payload: TestDataSourcePayload) =>
    adminRequest<DataSourceProbe>('/datasources/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  testProvider: (id: string) =>
    adminRequest<ProbeResult>(`/providers/${id}/test`, { method: 'POST' }),

  getUser: (id: string) => adminRequest<{ user: User }>(`/users/${id}`),

  createUser: (payload: CreateUserPayload) =>
    adminRequest<{ user: User }>('/users', { method: 'POST', body: JSON.stringify(payload) }),

  updateUser: (id: string, payload: UpdateUserPayload) =>
    adminRequest<{ user: User }>(`/users/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),

  deleteUser: (id: string, version: number) =>
    adminRequest<void>(`/users/${id}${toQuery({ version })}`, { method: 'DELETE' }),
}

function conversationHeaders(id?: string): HeadersInit | undefined {
  return id ? { 'X-Facetivo-Conversation': id } : undefined
}

const prometheusHome = (group: string) => group ? `/groups/${encodeURIComponent(group)}` : ''

export interface MCPTool {
  name: string
  description: string
  requiresConversation: boolean
}

export interface MCPWorkspace {
  id: string
  name: string
  tools: MCPTool[]
}

export interface MCPWorkspaceSelection {
  id: string
  tools: string[]
}

export type MCPGrantDuration = 'renewable' | '1d' | '7d' | '30d'

interface MCPGrant {
  id: string
  name: string
  createdAt: string
  expiresAt: string
  fixedExpiration: boolean
  workspaces: MCPWorkspace[]
}

const mcpGrantsPath = '/mcp/grants'
const mcpConsentPath = '/mcp/oauth/consent'
const mcpGrantPath = (id: string) => `${mcpGrantsPath}/${encodeURIComponent(id)}`

export const workbenchApi = {
  mcpGrants: {
    list: () => workbenchRequest<{ items: MCPGrant[], serverUrl: string }>(mcpGrantsPath),
    permissions: (id: string) => workbenchRequest<{ workspaces: MCPWorkspace[], selection: MCPWorkspaceSelection[] }>(`${mcpGrantPath(id)}/permissions`),
    updatePermissions: (id: string, workspaces: MCPWorkspaceSelection[]) => workbenchRequest<void>(`${mcpGrantPath(id)}/permissions`, {
      method: 'PUT', body: JSON.stringify({ workspaces }),
    }),
    revoke: (id: string) => workbenchRequest<void>(mcpGrantPath(id), {
      method: 'DELETE',
    }),
  },
  mcpConsent: {
    review: (request: string) => workbenchRequest<{ clientName: string, redirectHost: string, workspaces: MCPWorkspace[] }>(`${mcpConsentPath}?${request}`),
    respond: (request: string, approve: boolean, workspaces?: MCPWorkspaceSelection[], duration?: MCPGrantDuration) => workbenchRequest<{ redirectUrl: string }>(mcpConsentPath, {
      method: 'POST', body: JSON.stringify({ request, approve, workspaces, duration }),
    }),
  },
  prometheus: {
    connections: (group?: string) =>
      workbenchRequest<{ items: PrometheusConnectionRef[] }>(`/prometheus/connections${toQuery({ group })}`),
    metrics: (id: string, q?: string, group?: string, pattern?: string, cursor?: string) =>
      workbenchRequest<{ metrics: PrometheusMetrics }>(`/prometheus/connections/${encodeURIComponent(id)}/metrics${toQuery({ group, q, pattern, cursor })}`),
    patterns: (group: string) =>
      workbenchRequest<{ settings: PrometheusWorkspacePatterns }>(`${prometheusHome(group)}/prometheus/patterns`),
    savePatterns: (group: string, settings: PrometheusWorkspacePatterns) =>
      workbenchRequest<{ settings: PrometheusWorkspacePatterns }>(`${prometheusHome(group)}/prometheus/patterns`,
        { method: 'PUT', body: JSON.stringify(settings) }),
    agentPatterns: (group: string, agent: string) =>
      workbenchRequest<{ settings: PrometheusAgentPatterns }>(`${prometheusHome(group)}/agents/${encodeURIComponent(agent)}/prometheus-patterns`),
    saveAgentPatterns: (group: string, agent: string, settings: PrometheusAgentPatterns) =>
      workbenchRequest<{ settings: PrometheusAgentPatterns }>(`${prometheusHome(group)}/agents/${encodeURIComponent(agent)}/prometheus-patterns`,
        { method: 'PUT', body: JSON.stringify(settings) }),
    run: (id: string, input: PrometheusRunInput, group?: string) =>
      workbenchRequest<{ result: PrometheusResult }>(`/prometheus/connections/${encodeURIComponent(id)}/query${toQuery({ group })}`,
        { method: 'POST', body: JSON.stringify(input) }),
  },
  contentLanguage: () => workbenchRequest<ContentLanguageSetting>('/settings/content-language'),
  ...sqlRunEndpoints(workbenchRequest),
  submitSQLRun: (input: SQLRunInput) => workbenchRequest<{ run: SQLRun }>('/datasets/sql/runs', {
    method: 'POST', body: JSON.stringify(input),
  }),
  submitDatasetQuery: (input: Omit<SQLRunInput, 'script'>, signal: AbortSignal) =>
    workbenchRequest<{ runId: string }>('/dataset-queries', { method: 'POST', body: JSON.stringify(input), signal }),
  datasetQuery: (id: string, signal: AbortSignal) =>
    workbenchRequest<DatasetQueryState>(
      `/dataset-queries/${encodeURIComponent(id)}`, { signal }),
  releaseDatasetQuery: (id: string, signal: AbortSignal) =>
    workbenchRequest<void>(`/dataset-queries/${encodeURIComponent(id)}`, { method: 'DELETE', signal }),
  ...sharedEndpoints<WorkbenchDataset>(workbenchRequest),

  listDatasetDomains: (home: string) => workbenchRequest<DatasetDomainList>(`/dataset-domains${toQuery({ home })}`),

  groupDataAdmission: (id: string) => workbenchRequest<GroupDataAdmission>(`/groups/${encodeURIComponent(id)}/data-admission`),

  groupHandbookDefaults: (id: string) =>
    workbenchRequest<GroupHandbookSettings>(`/groups/${encodeURIComponent(id)}/handbook-defaults`),

  setGroupHandbookDefaults: (id: string, defaults: HandbookDefaults, expectedVersion: number) =>
    workbenchRequest<GroupHandbookSettings>(`/groups/${encodeURIComponent(id)}/handbook-defaults`, {
      method: 'PUT', body: JSON.stringify({ defaults, expectedVersion }),
    }),

  agentHandbookDefaults: (id: string) =>
    workbenchRequest<AgentHandbookSettings>(`/agents/${encodeURIComponent(id)}/handbook-defaults`),

  setAgentHandbookDefaults: (id: string, overrides: HandbookOverrides, expectedVersion: number) =>
    workbenchRequest<AgentHandbookSettings>(`/agents/${encodeURIComponent(id)}/handbook-defaults`, {
      method: 'PUT', body: JSON.stringify({ overrides, expectedVersion }),
    }),

  effectiveHandbookDefaults: (home: string, agentId?: string) =>
    workbenchRequest<EffectiveHandbookDefaults>(`/handbook/defaults${toQuery({ home, agentId })}`),

  agentDataScope: (groupId: string, agentId: string) => workbenchRequest<{
    custom: boolean; version: number; datasets: GroupDataChoice[]; domains: GroupDataChoice[]
  }>(`/groups/${encodeURIComponent(groupId)}/agents/${encodeURIComponent(agentId)}/data-scope`),

  setAgentDataScope: (groupId: string, agentId: string, expectedVersion: number, dataScope: AgentDataScope | null) =>
    workbenchRequest<{ dataScope: AgentDataScope | null; version: number }>(
      `/groups/${encodeURIComponent(groupId)}/agents/${encodeURIComponent(agentId)}/data-scope`,
      { method: 'PUT', body: JSON.stringify({ expectedVersion, dataScope }) },
    ),

  setGroupDataAdmission: (id: string, input: {
    mode: GroupDataAdmission['mode']; expectedVersion: number; datasetIds: string[]; domainIds: string[]
  }) => workbenchRequest<GroupDataAdmission>(`/groups/${encodeURIComponent(id)}/data-admission`, {
    method: 'PUT', body: JSON.stringify(input),
  }),

  groupAdmissionDatasets: (id: string, query: { q?: string; page: number; pageSize: number }) =>
    workbenchRequest<Paginated<GroupDatasetChoice>>(`/groups/${encodeURIComponent(id)}/data-admission/catalog${toQuery(query)}`),

  groupAdmissionDomains: (id: string) =>
    workbenchRequest<DatasetDomainList>(`/groups/${encodeURIComponent(id)}/data-admission/catalog?kind=domain`),


  // Presets live in a person's own space or their group's, and are installed into one conversation's
  // context. No platform permission: who may write is answered by membership. `home` is one space —
  // empty for the reader's own — and leaving it out asks for every space at once.
  listPresets: (query?: { home?: string; q?: string; page?: number; pageSize?: number; kind?: PresetKind }) =>
    workbenchRequest<Paginated<Preset>>(`/presets${toQuery(query)}`),

  // Where this person may write one: their groups. Their own space is not a row anywhere, so it is
  // the page that draws it.
  presetSpaces: () => workbenchRequest<{ items: Group[] }>('/presets/spaces'),

  getPreset: (id: string) => workbenchRequest<{ preset: Preset }>(`/presets/${encodeURIComponent(id)}`),
  namedPreset: (key: string, home: string) =>
    workbenchRequest<{ preset: Preset }>(`/presets/by-key/${encodeURIComponent(key)}${toQuery({ home })}`),

  createPreset: (payload: PresetPayload) =>
    workbenchRequest<{ preset: Preset }>('/presets', { method: 'POST', body: JSON.stringify(payload) }),

  updatePreset: (id: string, payload: PresetPayload) =>
    workbenchRequest<{ preset: Preset }>(`/presets/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),

  deletePreset: (id: string, version: number) =>
    workbenchRequest<void>(`/presets/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  listBriefs: (query?: { home?: string; q?: string; page?: number; pageSize?: number; published?: boolean }) =>
    workbenchRequest<Paginated<BriefSummary>>(`/briefs${toQuery(query)}`),

  brief: (id: string) => workbenchRequest<{ brief: Brief }>(`/briefs/${encodeURIComponent(id)}`),

  createBrief: (payload: BriefInput) =>
    workbenchRequest<{ brief: Brief }>('/briefs', { method: 'POST', body: JSON.stringify(payload) }),

  updateBrief: (id: string, payload: BriefInput) =>
    workbenchRequest<{ brief: Brief }>(`/briefs/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(payload) }),

  deleteBrief: (id: string, version: number) =>
    workbenchRequest<void>(`/briefs/${encodeURIComponent(id)}${toQuery({ version })}`, { method: 'DELETE' }),

  importBriefs: (payload: BriefImportInput) =>
    workbenchRequest<BriefImportResult>('/briefs/import', { method: 'POST', body: JSON.stringify(payload) }),

  conversationPresets: (conversationID: string) =>
    workbenchRequest<{
      assembly: PresetAssembly; installed: Preset[]; defaults?: HandbookDefaults; defaultBriefs?: EffectiveHandbookDefaults['briefs']
    }>(
      `/conversations/${conversationID}/presets`,
    ),

  installPreset: (conversationID: string, key: string) =>
    workbenchRequest<{ assembly: PresetAssembly; preset: Preset }>(
      `/conversations/${conversationID}/presets/${encodeURIComponent(key)}`,
      { method: 'PUT' },
    ),

  dropPreset: (conversationID: string, key: string) =>
    workbenchRequest<{ assembly: PresetAssembly }>(
      `/conversations/${conversationID}/presets/${encodeURIComponent(key)}`,
      { method: 'DELETE' },
    ),

  // The SQL statement names its own datasets.
  askStatement: (sql: string, groupId = '', domainId = '', conversationId?: string) =>
    workbenchRequest<DatasetAnswer>('/datasets/ask', {
      method: 'POST',
      headers: conversationHeaders(conversationId),
      body: JSON.stringify({ sql, ...(groupId ? { groupId } : {}), ...(domainId ? { domainId } : {}) }),
    }),

  // Ask a panel directly, including panels that are not saved on a dashboard yet.
  askPanel: (panel: DatasetPanelRequest, conditions?: QueryFilter[], groupId = '', conversationId?: string) =>
    workbenchRequest<DatasetAnswer>('/panels/ask', {
      method: 'POST',
      headers: conversationHeaders(conversationId),
      body: JSON.stringify({
        panel,
        ...(conditions && conditions.length > 0 ? { conditions } : {}),
        ...(groupId ? { groupId } : {}),
      }),
    }),

  // The same panel over the board's period and the period before it. Year on year and period on
  // period are computed by the server from the panel's own question.
  comparePanel: (
    panel: DatasetPanelRequest,
    compare: PanelCompareQuery,
    conditions?: QueryFilter[],
    groupId = '',
    conversationId?: string,
  ) =>
    workbenchRequest<PanelCompareAnswer>('/panels/compare', {
      method: 'POST',
      headers: conversationHeaders(conversationId),
      body: JSON.stringify({
        panel,
        compare,
        ...(conditions && conditions.length > 0 ? { conditions } : {}),
        ...(groupId ? { groupId } : {}),
      }),
    }),

  compareSQLPanel: (
    panel: SQLPanelCompareRequest,
    compare: PanelCompareQuery,
    conditions?: QueryFilter[],
    groupId = '',
    conversationId?: string,
  ) =>
    workbenchRequest<PanelCompareAnswer>('/panels/sql/compare', {
      method: 'POST',
      headers: conversationHeaders(conversationId),
      body: JSON.stringify({
        panel,
        compare,
        ...(conditions && conditions.length > 0 ? { conditions } : {}),
        ...(groupId ? { groupId } : {}),
      }),
    }),

  // Bytes the caller is holding, put away before they are needed: a picture pasted into the
  // composer has to exist somewhere before the message that refers to it is written.
  uploadObject: async (file: Blob, options: { prefix?: string; name?: string } = {}) => {
    const query = options.prefix ? `?prefix=${encodeURIComponent(options.prefix)}` : ''
    const response = await fetch(`${WORKBENCH_API}/objects${query}`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': file.type || 'application/octet-stream', 'Accept-Language': acceptLanguage() },
      body: file,
    })
    if (!response.ok) return parsed<{ object: StoredObject }>(response)
    return (await response.json()) as { object: StoredObject }
  },

  // The bytes of one object, as a URL a browser can draw: same origin, the session cookie travels,
  // and a response that never changes means the browser keeps it.
  storedObjectUrl: (id: string, filename?: string) =>
    `${WORKBENCH_API}/objects/${encodeURIComponent(id)}/body${toQuery({ download: filename })}`,

  // An object that was put away: where it sits, what its bytes are, and how many. Not the bytes
  // themselves — those are a resource of their own, for the same reason a page's text is.
  storedObject: (id: string) =>
    workbenchRequest<{ object: StoredObject }>(`/objects/${encodeURIComponent(id)}`),

  // What it holds, exactly as it was put away. The row said what its bytes were when it was written,
  // so the response says so too and nothing here guesses from the shape of them: JSON is read as
  // JSON, text as text, and anything else is the bytes it is.
  storedObjectBody: async <T>(id: string): Promise<T> => {
    const response = await fetch(`${WORKBENCH_API}/objects/${encodeURIComponent(id)}/body`, {
      credentials: 'include',
    })
    // A refusal is the same envelope every other call answers with, and `parsed` throws it as the
    // error a caller already knows how to catch — which is why this returns its promise.
    if (!response.ok) return parsed<T>(response)
    const type = response.headers.get('Content-Type') ?? ''
    return (type.includes('json') ? await response.json() : await response.text()) as T
  },

  // What the reader may read, newest first — everything, or narrowed to one prefix and a set of pairs.
  //
  // The two filters are the caller's own: a page names the prefix it writes under and the pairs it
  // wrote down, and both select among rows it could have found without naming anything. A shorter
  // prefix is more rows, which is how a page draws all of its own figures in one call. What it may
  // read is decided by the space a row was put in, on the server.
  //
  // `before` is the creation time of the last row a reader already has — a place in a list, rather
  // than a count of how many came before it, which is wrong the moment something new is written.
  storedObjects: (filter: {
    prefix?: string
    meta?: Record<string, string>
    limit?: number
    before?: string
  } = {}) => {
    const search = new URLSearchParams()
    if (filter.prefix) search.set('prefix', filter.prefix)
    for (const [key, value] of Object.entries(filter.meta ?? {})) {
      // One parameter per pair, everything after the first colon being the value: a page naming a
      // span writes a timestamp with colons in it.
      search.append('meta', `${key}:${value}`)
    }
    if (filter.limit) search.set('limit', String(filter.limit))
    if (filter.before) search.set('before', filter.before)
    const query = search.toString()
    return workbenchRequest<{ items: StoredObject[]; more: boolean }>(`/objects${query ? `?${query}` : ''}`)
  },

  listColumnValues: (slug: string, field: string, groupId = '', domainId = '', offset?: number) =>
    workbenchRequest<DatasetAnswer & { nextOffset?: number }>(`/datasets/${encodeURIComponent(slug)}/values${toQuery({
      field, group: groupId || undefined, domainId: domainId || undefined, offset,
    })}`),

  listMapKeys: (slug: string, field: string, groupId = '') =>
    workbenchRequest<{ items: string[] }>(`/datasets/${encodeURIComponent(slug)}/values?${new URLSearchParams({
      field, mapKeys: 'true', ...(groupId ? { group: groupId } : {}),
    })}`),

  // What a drawing reads before it knows what to put over a column: the columns by the name a
  // question writes, and the display name each carries. The answer only carries keys.
  // What a panel's field list reads before it knows what to offer: the columns by the name a
  // question writes, what each may be used for, and the display name it carries.
  datasetShape: (slug: string, query?: { group?: string; expressions?: boolean }, conversationId?: string) =>
    workbenchRequest<{ dataset: DatasetShape; sqlFunctions?: DatasetSQLCapability[]; sqlFeatures?: DatasetSQLCapability[] }>(`/datasets/${encodeURIComponent(slug)}/shape${toQuery(query)}`, {
      headers: conversationHeaders(conversationId),
    }),

  datasetDefinitions: (groupId: string, datasetId: string) =>
    workbenchRequest<{ items: DatasetDefinition[] }>(datasetDefinitionsPath(groupId, datasetId)),

  saveDatasetDefinition: (groupId: string, datasetId: string, item: DatasetDefinition) =>
    workbenchRequest<DatasetDefinition>(`${datasetDefinitionsPath(groupId, datasetId)}/${encodeURIComponent(item.name)}`, {
      method: 'PUT',
      body: JSON.stringify({ kind: item.kind, labels: item.labels, description: item.description, expression: item.expression, expectedVersion: item.version }),
    }),

  deleteDatasetDefinition: (groupId: string, datasetId: string, item: Pick<DatasetDefinition, 'name' | 'version'>) =>
    workbenchRequest<void>(`${datasetDefinitionsPath(groupId, datasetId)}/${encodeURIComponent(item.name)}`, {
      method: 'DELETE',
      body: JSON.stringify({ expectedVersion: item.version }),
    }),

  // Memory is the caller's own: nothing here takes an owner, because the owner is who asks.
  listMemories: (query?: string, page?: { page?: number; pageSize?: number }) =>
    workbenchRequest<Paginated<Memory>>(`/memories${toQuery({ query, ...page })}`),

  createMemory: (content: string) =>
    workbenchRequest<{ memory: Memory }>('/memories', {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  deleteMemory: (id: string) => workbenchRequest<void>(`/memories/${id}`, { method: 'DELETE' }),

  // Notes belong to a thread: same shape as memory, different owner and lifetime.
  listNotes: (conversationId: string, query?: string, page?: { page?: number; pageSize?: number }) =>
    workbenchRequest<Paginated<Note>>(
      `/conversations/${conversationId}/notes${toQuery({ query, ...page })}`,
    ),

  createNote: (conversationId: string, content: string) =>
    workbenchRequest<{ note: Note }>(`/conversations/${conversationId}/notes`, {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  deleteNote: (conversationId: string, id: string) =>
    workbenchRequest<void>(`/conversations/${conversationId}/notes/${id}`, { method: 'DELETE' }),

  listConnectors: (group: string) => workbenchRequest<{ items: Connector[] }>(`/connectors${toQuery({ group })}`),
  listConnectorDestinations: (group: string, id: string, view?: 'available') => workbenchRequest<{ items: ConnectorDestination[] }>(`/connectors/${id}/destinations${toQuery({ group, view })}`),
  testWeComConnection: (group: string, id: string | undefined, payload: { botId: string; secret?: string }, signal: AbortSignal) =>
    workbenchRequest<{ status: 'verified' | 'connected' }>(`/connectors${id ? `/${encodeURIComponent(id)}` : ''}/test${toQuery({ group })}`, {
      method: 'POST', body: JSON.stringify(payload), signal,
    }),
  startWeComDebug: (group: string, id: string, options: { includeHistory: boolean; durationMinutes: number }) =>
    workbenchRequest<{ session: WeComDebugSession }>(`/connectors/${encodeURIComponent(id)}/debug${toQuery({ group })}`,
      { method: 'POST', body: JSON.stringify(options) }),
  wecomDebug: (group: string, id: string, sessionId: string | undefined, before: string | undefined, signal: AbortSignal) =>
    workbenchRequest<{ session: WeComDebugSession | null }>(
      `/connectors/${encodeURIComponent(id)}/debug${sessionId ? '/' + encodeURIComponent(sessionId) : ''}${toQuery({ group, before })}`, { signal, cache: 'no-store' }),
  stopWeComDebug: (group: string, id: string, sessionId: string) =>
    workbenchRequest<void>(`/connectors/${encodeURIComponent(id)}/debug/${encodeURIComponent(sessionId)}${toQuery({ group })}`, { method: 'DELETE' }),
  createConnector: (group: string, payload: ConnectorInput) =>
    workbenchRequest<{ connector: Connector }>(`/connectors${toQuery({ group })}`, { method: 'POST', body: JSON.stringify(payload) }),
  updateConnector: (group: string, id: string, payload: ConnectorInput) =>
    workbenchRequest<{ connector: Connector }>(`/connectors/${id}${toQuery({ group })}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteConnector: (group: string, id: string) => workbenchRequest<void>(`/connectors/${id}${toQuery({ group })}`, { method: 'DELETE' }),

  externalToolConnections: (groupId: string) => workbenchRequest<{ items: ExternalToolConnection[] }>(`/external-tools/connections${toQuery({ groupId })}`),
  saveExternalToolConnection: (groupId: string, input: ExternalToolConnectionInput, id?: string) =>
    workbenchRequest<{ connection: ExternalToolConnection }>(`/external-tools/connections${id ? '/' + encodeURIComponent(id) : ''}${toQuery({ groupId })}`, {
      method: id ? 'PUT' : 'POST', body: JSON.stringify(input),
    }),
  deleteExternalToolConnection: (groupId: string, id: string, version: number) =>
    workbenchRequest<void>(`/external-tools/connections/${encodeURIComponent(id)}${toQuery({ groupId, version })}`, { method: 'DELETE' }),
  discoverExternalTools: (groupId: string, id: string, version: number) =>
    workbenchRequest<{ connection: ExternalToolConnection }>(`/external-tools/connections/${encodeURIComponent(id)}/discover${toQuery({ groupId })}`, {
      method: 'POST', body: JSON.stringify({ version }),
    }),
  publishExternalTools: (groupId: string, id: string, version: number, enabled: string[]) =>
    workbenchRequest<{ connection: ExternalToolConnection }>(`/external-tools/connections/${encodeURIComponent(id)}/operations${toQuery({ groupId })}`, {
      method: 'PUT', body: JSON.stringify({ version, enabled }),
    }),
  externalToolIdentities: (groupId: string) =>
    workbenchRequest<{ items: { id: string; name: string }[]; oauthAvailable: boolean; oauthCallbackBaseUrl?: string }>(`/external-tools/identities${toQuery({ groupId })}`),
  startExternalToolConnectionAuthorization: (groupId: string, id: string, version: number) =>
    workbenchRequest<{ url: string }>(`/external-tools/connections/${encodeURIComponent(id)}/authorizations/start${toQuery({ groupId })}`, {
      method: 'POST', body: JSON.stringify({ version }),
    }),
  externalToolCatalog: (groupId: string) => workbenchRequest<{ items: ExternalToolCatalogItem[] }>(`/external-tools/catalog${toQuery({ groupId })}`),
  startExternalToolAuthorization: (callId: string, expectedVersion: number) =>
    workbenchRequest<{ url: string }>('/external-tools/authorizations/start', { method: 'POST', body: JSON.stringify({ callId, expectedVersion }) }),
  externalToolAuthorizations: () => workbenchRequest<{ items: ExternalToolAuthorization[] }>('/external-tools/authorizations'),
  revokeExternalToolAuthorization: (id: string) =>
    workbenchRequest<void>(`/external-tools/authorizations/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  integrations: (group: string) => workbenchRequest<IntegrationIndex>(`/integrations${toQuery({ group, includeRuns: false })}`),
  draftOutboundChannels: (group: string, agentId?: string) =>
    workbenchRequest<OutboundChannelConfiguration>(`/integrations/outbound${toQuery({ group, ownerType: 'draft', agentId })}`),
  outboundChannels: (group: string, ownerType: ChannelBindingInput['ownerType'], ownerId: string) =>
    workbenchRequest<OutboundChannelConfiguration>(`/integrations/outbound${toQuery({ group, ownerType, ownerId })}`),
  saveChannel: (group: string, input: ChannelBindingInput, id?: string) =>
    workbenchRequest<{ binding: ChannelBinding }>(`/integrations/bindings${id ? '/' + encodeURIComponent(id) : ''}${toQuery({ group })}`,
      { method: id ? 'PUT' : 'POST', body: JSON.stringify(input) }),
  deleteChannel: (group: string, id: string) => workbenchRequest<void>(`/integrations/bindings/${encodeURIComponent(id)}${toQuery({ group })}`, { method: 'DELETE' }),
  testChannel: (group: string, id: string, payload?: Record<string, unknown>) =>
    workbenchRequest<{ run: ChannelRun }>(`/integrations/bindings/${encodeURIComponent(id)}/test${toQuery({ group })}`, { method: 'POST', body: JSON.stringify({ payload }) }),
  previewChannelSchedule: (group: string, schedule: ChannelSchedule) =>
    workbenchRequest<{ nextRuns: string[] }>(`/integrations/preview-schedule${toQuery({ group })}`, { method: 'POST', body: JSON.stringify(schedule) }),
  createIntegrationEndpoint: (group: string, name: string) =>
    workbenchRequest<{ endpoint: IntegrationEndpoint; secret: string }>(`/integrations/endpoints${toQuery({ group })}`, { method: 'POST', body: JSON.stringify({ name }) }),
  deleteIntegrationEndpoint: (group: string, id: string) =>
    workbenchRequest<void>(`/integrations/endpoints/${encodeURIComponent(id)}${toQuery({ group })}`, { method: 'DELETE' }),
  channelRuns: (group: string, query: string, page: number) =>
    workbenchRequest<Paginated<ChannelRun>>(`/integrations/runs${toQuery({ group, query, page, pageSize: 30 })}`),
  channelRun: (group: string, id: string) =>
    workbenchRequest<{ run: ChannelRun }>(`/integrations/runs/${encodeURIComponent(id)}${toQuery({ group })}`),
  retryChannelRun: (group: string, id: string) =>
    workbenchRequest<{ run: ChannelRun }>(`/integrations/runs/${encodeURIComponent(id)}/retry${toQuery({ group })}`, { method: 'POST' }),
  retryChannelDelivery: (group: string, runId: string, toolCallId: string) =>
    workbenchRequest<{ delivery: ChannelDeliveryRetry }>(`/integrations/runs/${encodeURIComponent(runId)}/deliveries/${encodeURIComponent(toolCallId)}/retry${toQuery({ group })}`, { method: 'POST' }),

  // A saved way of working. The tool catalogue comes from the registry rather than a table kept
  // in this page: a page's copy of what a tool does would be somebody else's knowledge, and the
  // one place that knows what a tool means is the domain that wrote it.
  listTools: () => workbenchRequest<{ items: ToolInfo[] }>('/tools'),

  listAgents: (query?: { home?: string; q?: string; page?: number; pageSize?: number }) =>
    workbenchRequest<Paginated<Agent>>(`/agents${toQuery(query)}`),

  getAgent: (id: string) => workbenchRequest<{ agent: Agent }>(`/agents/${id}`),

  createAgent: (payload: AgentPayload) =>
    workbenchRequest<{ agent: Agent }>('/agents', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateAgent: (id: string, payload: AgentPayload & { expectedVersion: number }) =>
    workbenchRequest<{ agent: Agent }>(`/agents/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteAgent: (id: string, version: number) =>
    workbenchRequest<void>(`/agents/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  // The thread copies the agent's configuration on the server: the page cannot be the place that
  // decides what a thread was made from.
  startAgentConversation: (id: string) =>
    workbenchRequest<{ conversation: Conversation }>(`/agents/${id}/conversations`, { method: 'POST' }),

  agentShareTargets: (q: string, page = 1) =>
    workbenchRequest<AgentShareTargets>(`/agents/share-targets${toQuery({ q, page })}`),

  listAgentGrants: (id: string) =>
    workbenchRequest<{ grants: AgentGrant[] }>(`/agents/${id}/grants`),

  setAgentGrants: (id: string, grants: AgentGrant[]) =>
    workbenchRequest<{ grants: AgentGrant[] }>(`/agents/${id}/grants`, {
      method: 'PUT',
      body: JSON.stringify({ grants }),
    }),

  // Pages. The list is flat because the tree is a shape the page paints, not a shape the server
  // decides — and a nested reply would have to answer what happens to a page whose parent is gone.
  // A page holds top-level pages and everything filed under them, so a page of the tree is never
  // half a branch.
  listDocuments: (query?: { group?: string; page?: number; pageSize?: number }) =>
    workbenchRequest<Paginated<DocumentNode>>(`/documents${toQuery(query)}`),

  documentLibrary: (query: { group: string; q?: string; filter?: 'drafts' | 'reading'; page: number; pageSize: number }) =>
    workbenchRequest<Paginated<DocumentLibraryEntry>>(`/documents${toQuery({ ...query, view: 'library' })}`),

  // Which documents run as written without asking: one document as it is, one writer's, one space's.
  // Kept by the server, so the answer is the same in every browser this person signs in from.
  documentTrusts: () =>
    workbenchRequest<{ items: { type: 'user' | 'group' | 'document'; id: string; bodySha256?: string }[] }>(
      '/document-trust',
    ),
  setDocumentTrust: (type: 'user' | 'group' | 'document', id: string, trusted: boolean) =>
    workbenchRequest<void>('/document-trust', {
      method: 'PUT',
      body: JSON.stringify({ type, id, trusted }),
    }),

  // One call, and the polled one: the metadata every few seconds, the text only when its digest
  // moved. See `getDocument` above.
  getDocument,

  // Autosave uses the same published version and draft revision the editor is working from.
  saveDraft: async (id: string, payload: {
    title: string; body: string; expectedVersion: number; draftRevision: NonNullable<DocumentPayload['draftRevision']>
    rebaseDraft?: boolean
  }) => {
    const saved = await workbenchRequest<{ draft: DocumentDraft }>(
      `/documents/${encodeURIComponent(id)}/draft`,
      { method: 'PUT', body: JSON.stringify(payload) },
    )
    rememberText(id, 'draft', saved.draft.bodySha256, payload.body)
    forgetMeta(id)
    return saved
  },

  discardDraft: async (id: string, revision: Pick<DocumentDraft, 'seq' | 'updatedAt'> | null, expectedVersion?: number) => {
    const query = toQuery({ seq: revision?.seq ?? 0, updatedAt: revision?.updatedAt, expectedVersion })
    const result = await workbenchRequest<{ removed: boolean }>(`/documents/${encodeURIComponent(id)}/draft${query}`, { method: 'DELETE' })
    forgetMeta(id)
    return result
  },

  // The editor can start a new page without publishing it.
  createDocument: (payload: {
    title?: string
    body?: string
    format?: DocumentFormat
    draftOnly?: boolean
    parentId?: string | null
    /** The group whose tree the page is created in; null or absent is the caller's own. */
    groupId?: string | null
  }) =>
    workbenchRequest<{ document: Document }>('/documents', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // One save, and the version it was made against: a second tab that saves on top of an edit it
  // never saw is told so rather than silently winning.
  updateDocument: async (id: string, payload: DocumentPayload) => {
    const saved = await workbenchRequest<{ document: Document }>(`/documents/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    })
    rememberText(id, 'document', saved.document.bodySha256, saved.document.body)
    forgetMeta(id)
    return saved
  },

  documentVersions: (id: string, before?: number) =>
    workbenchRequest<AssetVersionPage<DocumentVersionSummary>>(`/documents/${encodeURIComponent(id)}/versions${toQuery({ before, limit: 30 })}`),

  documentVersion: (id: string, version: number) =>
    workbenchRequest<{ version: DocumentVersion }>(`/documents/${encodeURIComponent(id)}/versions/${version}`),

  restoreDocumentVersion: async (id: string, version: number, expectedVersion: number) => {
    const saved = await workbenchRequest<{ document: Document }>(`/documents/${encodeURIComponent(id)}/versions/${version}/restore`, {
      method: 'POST', body: JSON.stringify({ expectedVersion }),
    })
    rememberText(id, 'document', saved.document.bodySha256, saved.document.body)
    forgetMeta(id)
    return saved
  },

  // Both gestures of a drag: a new parent, and a place among that parent's children. Children
  // follow their parent, so moving a page moves its subtree.
  //
  // `groupId` is the other half of a move: the home it lands in. Absent keeps the one it has, an
  // empty string takes it back to the person's own tree, and a group publishes it there.
  moveDocument: (
    id: string,
    payload: { groupId?: string; parentId: string | null; beforeId: string | null },
  ) =>
    workbenchRequest<{ document: Document }>(`/documents/${encodeURIComponent(id)}/move`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteDocument: (id: string, version: number) =>
    workbenchRequest<void>(`/documents/${encodeURIComponent(id)}${toQuery({ version })}`, {
      method: 'DELETE',
    }),

  listConversations: (params?: { cursor?: string; limit?: number; group?: string; q?: string; agent?: string }) =>
    workbenchRequest<{ items: Conversation[]; nextCursor: string }>(
      `/conversations${toQuery({
        cursor: params?.cursor,
        limit: params?.limit,
        group: params?.group,
        q: params?.q,
      })}`,
    ),

  // One conversation on its own. The list is paged, so a link can point at a thread the
  // first page does not carry.
  getConversation: (id: string) =>
    workbenchRequest<{ conversation: Conversation }>(`/conversations/${id}`),

  conversationSnapshot: (id: string) =>
    workbenchRequest<ConversationSnapshot>(`/conversations/${encodeURIComponent(id)}/snapshot`),

  submitConversationTurn: (id: string, payload: { clientMessageId: string; content: string; briefIds?: string[] }) =>
    workbenchRequest<{ turn: ConversationTurn; message: ChatMessage }>(`/conversations/${encodeURIComponent(id)}/turns`, {
      method: 'POST', body: JSON.stringify(payload),
    }),

  cancelTurn: (id: string) =>
    workbenchRequest<{ turn: ConversationTurn }>(`/turns/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),

  respondInteraction: (id: string, payload: { requestId: string; expectedVersion: number; action: 'answer' | 'skip'; content?: string }) =>
    workbenchRequest<{ turn: ConversationTurn }>(`/interactions/${encodeURIComponent(id)}/respond`, {
      method: 'POST', body: JSON.stringify(payload),
    }),

  createConversation: (payload: CreateConversationPayload) =>
    workbenchRequest<{ conversation: Conversation }>('/conversations', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateConversation: (id: string, payload: Partial<CreateConversationPayload> & { expectedVersion?: number }) =>
    workbenchRequest<{ conversation: Conversation }>(`/conversations/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteConversation: (id: string, version: number) =>
    workbenchRequest<void>(`/conversations/${id}${toQuery({ version })}`, { method: 'DELETE' }),

  // 1 up, -1 down, 0 withdrawn. The response is empty: the page already drew the choice.
  rateMessage: (id: string, rating: number) =>
    workbenchRequest<void>(`/messages/${id}/feedback`, {
      method: 'PUT',
      body: JSON.stringify({ rating }),
    }),

  createConversationShare: (id: string, payload: { messageIds: string[]; includeTools: boolean; includeImages: boolean; expiresInDays: number; title?: string }) =>
    workbenchRequest<{ share: SharedConversation }>(`/conversations/${id}/shares`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  conversationShares: (id: string) =>
    workbenchRequest<{ shares: ConversationShareSummary[] }>(`/conversations/${id}/shares`),

  revokeConversationShare: (token: string) =>
    workbenchRequest<void>(`/shares/${token}`, { method: 'DELETE' }),

  /** The public side: no account, the token is the whole authorization. */
  sharedConversation: (token: string) =>
    workbenchRequest<{ share: SharedConversation }>(`/shared/${token}`),

  listDashboards: (query?: { group?: string; q?: string; page?: number; pageSize?: number }) =>
    workbenchRequest<Paginated<DashboardSummary>>(`/dashboards${toQuery(query)}`),

  dashboard: (id: string) =>
    workbenchRequest<{ dashboard: Dashboard }>(`/dashboards/${encodeURIComponent(id)}`),

  dashboardVersions: (id: string, before?: number) =>
    workbenchRequest<AssetVersionPage<DashboardVersionSummary>>(`/dashboards/${encodeURIComponent(id)}/versions${toQuery({ before, limit: 30 })}`),

  dashboardVersion: (id: string, version: number) =>
    workbenchRequest<{ version: DashboardVersion }>(`/dashboards/${encodeURIComponent(id)}/versions/${version}`),

  restoreDashboardVersion: (id: string, version: number, expectedVersion: number) =>
    workbenchRequest<{ dashboard: Dashboard }>(`/dashboards/${encodeURIComponent(id)}/versions/${version}/restore`, {
      method: 'POST', body: JSON.stringify({ expectedVersion }),
    }),

  dashboardDraft: (id: string) =>
    workbenchRequest<{ draft: DashboardDraft | null }>(`/dashboards/${encodeURIComponent(id)}/draft`),

  createDashboardDraft: (payload: DashboardInput) =>
    workbenchRequest<{ dashboard: Dashboard; draft: DashboardDraft }>('/dashboards/drafts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  saveDashboardDraft: (id: string, payload: Pick<DashboardInput, 'name' | 'description' | 'body'> & {
    expectedDraftVersion: number; baseVersion: number
  }) => workbenchRequest<{ draft: DashboardDraft }>(`/dashboards/${encodeURIComponent(id)}/draft`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  }),

  publishDashboardDraft: (id: string, expectedDraftVersion: number) =>
    workbenchRequest<{ dashboard: Dashboard }>(`/dashboards/${encodeURIComponent(id)}/draft/publish`, {
      method: 'POST',
      body: JSON.stringify({ expectedDraftVersion }),
    }),

  discardDashboardDraft: (id: string, version: number) =>
    workbenchRequest<void>(`/dashboards/${encodeURIComponent(id)}/draft${toQuery({ version })}`, { method: 'DELETE' }),

  // Where dashboards can be put. The page builds one tree from this and the list above. `total` is
  // what the tree would hold if it were not cut at the ceiling.
  listFolders: (query?: { group?: string }) =>
    workbenchRequest<{ items: DashboardFolder[]; total: number }>(`/dashboard-folders${toQuery(query)}`),

  createFolder: (payload: { name: string; parentId?: string | null; groupId?: string | null }) =>
    workbenchRequest<{ folder: DashboardFolder }>('/dashboard-folders', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  renameFolder: (id: string, name: string) =>
    workbenchRequest<{ folder: DashboardFolder }>(`/dashboard-folders/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ name }),
    }),

  deleteFolder: (id: string) =>
    workbenchRequest<void>(`/dashboard-folders/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Moving a dashboard changes where it sits and nothing else: its body and its version are untouched.
  moveDashboard: (id: string, folderId: string | null) =>
    workbenchRequest<{ dashboard: Dashboard }>(`/dashboards/${encodeURIComponent(id)}/move`, {
      method: 'POST',
      body: JSON.stringify({ folderId }),
    }),

  createDashboard: (payload: DashboardInput) =>
    workbenchRequest<{ dashboard: Dashboard }>('/dashboards', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // A whole body, so the verb is PUT: sending the same one twice leaves the same dashboard.
  updateDashboard: (id: string, payload: DashboardInput) =>
    workbenchRequest<{ dashboard: Dashboard }>(`/dashboards/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  deleteDashboard: (id: string, version: number) =>
    workbenchRequest<void>(`/dashboards/${encodeURIComponent(id)}${toQuery({ version })}`, {
      method: 'DELETE',
    }),
}
