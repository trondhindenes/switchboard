// Typed client for the Switchboard API.

export type FlagType = 'boolean' | 'string' | 'number' | 'json'

export interface Variation {
  name: string
  value: unknown
  description?: string
}

export interface Flag {
  id: number
  key: string
  name: string
  description: string
  type: FlagType
  variations: Variation[]
  tags: string[]
  archived: boolean
  clientSide: boolean
  createdAt: string
  updatedAt: string
}

export type Operator =
  | 'eq' | 'ne' | 'co' | 'sw' | 'ew' | 'in' | 'not_in' | 'gt' | 'ge' | 'lt' | 'le' | 'pr' | 'not_pr'

export interface Condition {
  attribute?: string
  operator?: Operator
  value?: unknown
  segment?: string
  negate?: boolean
}

export type MatchMode = 'all' | 'any'

export interface Serve {
  type: 'variation' | 'percentage'
  variation?: string
  percentages?: Record<string, number>
}

export interface Rule {
  id: string
  name: string
  disabled: boolean
  mode: 'builder' | 'raw'
  match: MatchMode
  conditions: Condition[]
  rawQuery?: string
  serve: Serve
}

export interface FlagEnvironment {
  flagKey: string
  environmentKey: string
  enabled: boolean
  trackEvents: boolean
  rules: Rule[]
  defaultServe: Serve
  updatedAt: string
}

export interface FlagEnvStatus {
  enabled: boolean
  pending: boolean
  deployedVersion: string
  error?: string
}

export interface FlagListItem extends Flag {
  environments: Record<string, FlagEnvStatus>
}

export interface FlagDetail {
  flag: Flag
  environments: Record<string, FlagEnvironment>
  deployed: Record<string, unknown>
  status: Record<string, FlagEnvStatus>
}

export interface Environment {
  id: number
  key: string
  name: string
  sortOrder: number
  createdAt: string
}

export interface FlagError {
  flagKey: string
  message: string
}

export interface Deployment {
  id: number
  environmentKey: string
  version: number
  comment: string
  actor: string
  status: 'published' | 'confirmed'
  rollbackOf?: number
  createdAt: string
  confirmedAt?: string
  flagCount: number
  snapshot?: Record<string, unknown>
}

export interface EnvironmentView extends Environment {
  latestDeployment: Deployment | null
  pendingCount: number
  errorCount: number
  errors: FlagError[]
}

export interface Change {
  flagKey: string
  kind: 'added' | 'removed' | 'changed'
  before?: unknown
  after?: unknown
}

export interface Segment {
  id: number
  key: string
  name: string
  description: string
  match: MatchMode
  conditions: Condition[]
  updatedAt: string
  query?: string
  error?: string
  usedBy?: string[]
}

export interface ContextAttribute {
  name: string
  type: 'string' | 'number' | 'boolean' | 'list'
  description: string
}

export interface AuditEntry {
  id: number
  at: string
  actor: string
  action: string
  entityType: string
  entityKey: string
  environmentKey?: string
  details?: unknown
}

export interface EvalResult {
  flagKey: string
  value: unknown
  variant: string
  reason: string
  ruleName?: string
  ruleIndex?: number
  errorCode?: string
  errorMessage?: string
}

export interface OperatorInfo {
  value: Operator
  label: string
  input: 'scalar' | 'list' | 'text' | 'none'
}

export interface Meta {
  actor: string
  publicUrl: string
  signedWebhooks: boolean
  relayConfigPath: string
  operators: OperatorInfo[]
}

export type APIKeyKind = 'server' | 'client'

export interface APIKey {
  id: number
  environmentKey: string
  name: string
  kind: APIKeyKind
  key?: string
  createdBy: string
  createdAt: string
  revokedBy?: string
  revokedAt?: string
}

export interface FlagStats {
  total: number
  users: number
  defaultCount: number
  lastEvaluated: string | null
  series: { bucket: string; variation: string; count: number }[]
  variations: { variation: string; count: number; users: number }[]
  versions: { version: string; count: number; firstSeen: string; lastSeen: string }[]
}

export interface UsageRow {
  flagKey: string
  total: number
  users: number
  defaultCount: number
  lastEvaluated: string | null
  variations: number
  known: boolean
  archived: boolean
  name?: string
  createdAt?: string
}

export type Range = '1h' | '24h' | '7d' | '30d' | '90d'

export class ApiError extends Error {
  status: number
  details: unknown
  constructor(status: number, message: string, details?: unknown) {
    super(message)
    this.status = status
    this.details = details
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (res.status === 204) return undefined as T
  const text = await res.text()
  let data: unknown = undefined
  try {
    data = text ? JSON.parse(text) : undefined
  } catch {
    data = text
  }
  if (!res.ok) {
    const err = data as { error?: string; details?: unknown } | undefined
    throw new ApiError(res.status, err?.error ?? `Request failed (${res.status})`, err?.details)
  }
  return data as T
}

const enc = encodeURIComponent

export const api = {
  meta: () => request<Meta>('GET', '/api/meta'),

  environments: () => request<EnvironmentView[]>('GET', '/api/environments'),
  createEnvironment: (e: { key: string; name: string; sortOrder: number }) =>
    request<Environment>('POST', '/api/environments', e),
  updateEnvironment: (key: string, e: { name: string; sortOrder: number }) =>
    request<Environment>('PUT', `/api/environments/${enc(key)}`, e),
  deleteEnvironment: (key: string) => request<void>('DELETE', `/api/environments/${enc(key)}`),
  pending: (env: string) =>
    request<{ latestVersion: number; changes: Change[]; errors: FlagError[] }>('GET', `/api/environments/${enc(env)}/pending`),
  deploy: (env: string, comment: string) =>
    request<Deployment>('POST', `/api/environments/${enc(env)}/deploy`, { comment }),
  deployments: (env: string) => request<Deployment[]>('GET', `/api/environments/${enc(env)}/deployments`),
  deployment: (env: string, version: number) =>
    request<{ deployment: Deployment; changes: Change[] }>('GET', `/api/environments/${enc(env)}/deployments/${version}`),
  rollback: (env: string, version: number, comment: string) =>
    request<Deployment>('POST', `/api/environments/${enc(env)}/deployments/${version}/rollback`, { comment }),
  apiKeys: (revoked = false) => request<APIKey[]>('GET', `/api/api-keys${revoked ? '?revoked=true' : ''}`),
  createAPIKey: (env: string, k: { name: string; kind: APIKeyKind }) =>
    request<APIKey>('POST', `/api/environments/${enc(env)}/api-keys`, k),
  revokeAPIKey: (id: number) => request<APIKey>('DELETE', `/api/api-keys/${id}`),
  relayConfig: async () => {
    const res = await fetch('/api/relay-config')
    return res.text()
  },

  flags: (archived = false) => request<FlagListItem[]>('GET', `/api/flags${archived ? '?archived=true' : ''}`),
  flag: (key: string) => request<FlagDetail>('GET', `/api/flags/${enc(key)}`),
  createFlag: (f: Partial<Flag>) => request<Flag>('POST', '/api/flags', f),
  updateFlag: (key: string, f: Partial<Flag>) => request<Flag>('PUT', `/api/flags/${enc(key)}`, f),
  deleteFlag: (key: string) => request<void>('DELETE', `/api/flags/${enc(key)}`),
  saveTargeting: (key: string, env: string, fe: Partial<FlagEnvironment>) =>
    request<FlagEnvironment>('PUT', `/api/flags/${enc(key)}/environments/${enc(env)}`, fe),
  previewTargeting: (key: string, env: string, fe: Partial<FlagEnvironment>) =>
    request<{ valid: boolean; error?: string; config?: unknown }>(
      'POST', `/api/flags/${enc(key)}/environments/${enc(env)}/preview`, fe),

  evaluate: (req: {
    environment: string
    source?: 'draft' | 'deployed'
    flagKey?: string
    context: Record<string, unknown>
    targeting?: Partial<FlagEnvironment>
  }) => request<{ results: EvalResult[]; errors: FlagError[] }>('POST', '/api/evaluate', req),
  validateQuery: (query: string) => request<{ valid: boolean; error?: string }>('POST', '/api/validate-query', { query }),

  segments: () => request<Segment[]>('GET', '/api/segments'),
  saveSegment: (s: Partial<Segment> & { key: string }) => request<Segment>('PUT', `/api/segments/${enc(s.key)}`, s),
  deleteSegment: (key: string) => request<void>('DELETE', `/api/segments/${enc(key)}`),

  attributes: () => request<ContextAttribute[]>('GET', '/api/attributes'),
  saveAttribute: (a: ContextAttribute) => request<ContextAttribute>('PUT', `/api/attributes/${enc(a.name)}`, a),
  deleteAttribute: (name: string) => request<void>('DELETE', `/api/attributes/${enc(name)}`),

  audit: (q: { entityType?: string; entityKey?: string; env?: string; before?: number; limit?: number }) => {
    const p = new URLSearchParams()
    Object.entries(q).forEach(([k, v]) => v !== undefined && v !== '' && p.set(k, String(v)))
    return request<AuditEntry[]>('GET', `/api/audit?${p}`)
  },

  flagStats: (key: string, env: string, range: Range) =>
    request<{ from: string; bucket: string; stats: FlagStats }>(
      'GET', `/api/stats/flags/${enc(key)}?env=${enc(env)}&range=${range}`),
  usage: (env: string, range: Range) =>
    request<{ from: string; bucket: string; series: { bucket: string; count: number }[]; flags: UsageRow[] }>(
      'GET', `/api/stats/usage?env=${enc(env)}&range=${range}`),
}
