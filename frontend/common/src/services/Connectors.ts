// The connector registry's types (forge 07b), as its live queries give
// them: useQuery<ContractList>('connectors.contracts', {search?}),
// useQuery<TypeList>('connectors.types', {contract?, search?, direction?})
// and useQuery('connectors.describe', {ref}).

export interface ConnectorMeta {
  title: string
  description: string
  tags: string[]
  icon?: string
}

export interface ConnectorExample {
  title?: string
  args: unknown
  result: unknown
}

export interface ConnectorOperation {
  id: string
  title: string
  description: string
  args: unknown // JSON Schema, an object
  result: unknown // JSON Schema, an object
  examples: ConnectorExample[]
  effect: 'read' | 'write' | 'send'
  destructive?: boolean
  /** Only a person may ask for it, at the moment they ask: never an agent, an app, a job or the chat. */
  person?: boolean
  key?: string
  errors?: string[]
  callbacks?: { event: string; correlate: { result: string; event: string } }[]
  remote?: string
}

export interface ConnectorEvent {
  id: string
  title: string
  description: string
  payload: unknown
  example: unknown
  idFields: string[]
  delivery: ('watch' | 'callback')[]
  subscription?: string
}

export interface Contract {
  id: string
  version: number
  meta: ConnectorMeta
  operations: ConnectorOperation[]
  events?: ConnectorEvent[]
}

export interface ContractInfo {
  contract: Contract
  ref: string // id@version
  source: 'builtin' | 'announced' | 'discovered'
  types: string[]
  online: boolean
  needsConnection: boolean
}

export interface ContractList {
  contracts: ContractInfo[]
}

export interface ConnectorType {
  id: string
  contracts: string[]
  meta: ConnectorMeta
  settings?: unknown
  noConnection?: boolean
  source: 'builtin' | 'scripted'
  discovers?: boolean
  receives?: string
  exclusive?: boolean
  // oauth: the provider it signs in with and the scopes it asks for (forge 26a-1)
  oauth?: { provider: string; scopes: string[]; extra?: Record<string, string> }
  // link: it signs in on a page its service makes (forge 83b-1), or with a
  // code the service gives its person to bring here (forge 83b-3)
  link?: { title: string; note?: string; leaving?: string; code?: { title: string; note?: string; page?: string } }
}

export interface TypeInfo {
  type: ConnectorType
  source: string
  direction: 'outbound'
  online: boolean
  instances: number
}

export interface SurfaceEntry {
  surface: { id: string; meta: ConnectorMeta }
  direction: 'inbound'
  online: boolean
  instances: number
}

export interface TypeList {
  types: TypeInfo[]
  surfaces: SurfaceEntry[]
}

// Connections (forge 07c): useQuery<ConnectionList>('connections.list',
// {type?, contract?}), useQuery<ConnectionDescription>('connections.describe',
// {id}), sent by connection.* commands (create and update with
// {secret: true}) and tested by the connection.test call. A secret is
// only ever {set}.
export type ConnectionStatus = 'ok' | 'error' | 'disabled'

export interface ConnectionOptions {
  pollInterval?: string
  since?: string // YYYY-MM-DD
  paused?: boolean
}

export interface Connection {
  id: string
  name: string
  type: string
  owner: string // tenant, or user:<id>
  settings: Record<string, unknown>
  secrets: Record<string, { set: boolean }>
  status: ConnectionStatus
  lastError?: string
  checkedAt?: string
  options: ConnectionOptions
  // account: who signed it in, for a type with OAuth (forge 26a-1)
  account?: string
  // hook: its hook's registration with the service (forge 26b-2)
  hook?: { url?: string; events?: string[]; registered?: boolean; manual?: boolean; error?: string; at: string }
  createdAt: string
  updatedAt: string
}

export interface ConnectionList {
  connections: Connection[]
}

export interface ConnectionDescription {
  connection: Connection | null
  type?: TypeInfo
  // oauth: its type's provider, for Sign in with … (forge 26a-1); appPage
  // is where an account chooses what the registered app may reach (forge 393e)
  oauth?: { provider: string; title: string; appPage?: string }
  // hook: where its service pushes callbacks, to those who manage it (forge 26b-1)
  hook?: { id: string; path: string }
}

// How to register with a provider (forge 099-102):
// useQuery<SignInGuideResult>('connectors.signInGuide', { provider })
export interface SignInGuideResult {
  guide: { title: string; text: string } | null
}

// The message the OAuth callback's popup posts to the window that opened
// it (forge 26a-1)
export interface OAuthResult {
  type: 'connector.oauth'
  connection: string
  account?: string
  error?: string
  message?: string
}

export interface ConnectionTestResult {
  ok: boolean
  error?: { code: string; message: string; retryable: boolean }
}

// The Jobs view's event sources: useQuery<SourceList>('connectors.sources', {})
export interface EventSource {
  connection: string
  name: string
  type: string
  contracts: string[]
  online: boolean
  holder?: { adapter: string; instance: string; host: string; since: string; lastError?: string; lastErrorAt?: string }
  cursorAt?: string
  lastEvent?: string
}

export interface SourceList {
  sources: EventSource[]
}

// The node types the Palette makes from a contract
export const callNode = 'connector.call'
export const onNode = 'connector.on'
