// Client for the backend identity REST handlers
// (backend/features/identity/rest/identityhandlers): sign-in, sessions and
// the user's own account (documentation/MultiTenant.md). The session's
// tokens are HTTP-only cookies the browser never reads; responses carry only
// the access token's expiry. These requests never refresh the session
// themselves (noRefresh).

import { http, type ResponseStatus } from './http/client.ts'

export { ServiceError } from './http/client.ts'

// Wire DTOs mirroring backend/features/identity/rest/identitydto. uint64 IDs
// are strings, since a JavaScript number cannot hold every uint64.

export interface User {
  id: string
  username: string
  displayName: string
  email?: string
  superAdmin: boolean // holds Super Administrator on the application
  disabled?: boolean
}

export interface Tenant {
  id: string
  name: string
}

export interface Account {
  user: User
  tenantId: string // the active tenant
  tenants: Tenant[]
}

export interface StatusResponse extends ResponseStatus {
  singleUser: boolean // no accounts yet: no sign-in, and setup is available
  signedIn: boolean
  account?: Account
}

export interface SessionResponse extends ResponseStatus {
  expiresAt?: string // RFC 3339: when the access token expires
  account?: Account // when it changed
  step?: Step // no session yet: the password was right, and this comes next
  codes?: string[] // recovery codes just made, given this once
}

export type StepMethod = 'app' | 'recovery'

// A sign-in's second step (forge 88l-2). setUp is an account that must set
// up a method before it opens.
export interface Step {
  id: string
  methods: StepMethod[]
  setUp?: boolean
}

export interface GiveStepRequest {
  id: string
  method?: StepMethod
  code: string
  factorId?: string // the method being set up
  name?: string
}

// A way to pass the second step
export interface Factor {
  id: string
  kind: 'app'
  name: string
  addedAt?: string
  lastUsedAt?: string
}

export interface FactorsResponse extends ResponseStatus {
  factors: Factor[]
  codesLeft: number
  confirmed: boolean // the person proved who they are a moment ago
  codes?: string[]
  expiresAt?: string // of the new session, when turning it on ended the others
  // Only from factors(): one is needed before Axiom keeps a password or key
  // of another service, what it keeps already, and when signing in asks
  needed?: boolean
  kept?: string[]
  askedFrom?: string
}

export interface BeginFactorResponse extends ResponseStatus {
  factorId?: string
  key?: string
  uri?: string // otpauth:
  picture?: string // the uri as a QR code, a data URL
}

export interface SetupRequest {
  tenantName: string
  username: string
  displayName?: string
  email?: string
  password: string
}

export interface LoginRequest {
  username: string
  password: string
  tenantId?: string
}

export interface UpdateAccountRequest {
  displayName?: string
  email?: string
  currentPassword?: string
  newPassword?: string
}

const quiet = { noRefresh: true }

// What signs somebody in is never captured
const secret = { capture: false }

export const Identity = {
  async status(): Promise<StatusResponse> {
    return (await http.get<StatusResponse>('/identity/status', quiet)).data
  },

  async setup(request: SetupRequest): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/setup', request, { ...quiet, ...secret })).data
  },

  async login(request: LoginRequest): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/login', request, { ...quiet, ...secret })).data
  },

  // Rotates the refresh cookie; a 401 session_ended means signing in again
  async refresh(): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/refresh', undefined, quiet)).data
  },

  async logout(): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/logout', undefined, quiet)).data
  },

  async switchTenant(tenantId: string): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/switch-tenant', { tenantId })).data
  },

  // A new password ends the user's other sessions and starts a new one here
  async updateAccount(request: UpdateAccountRequest): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/account', request, secret)).data
  },

  // The second step of a sign-in; a 401 step_ended means the password again
  async giveStep(request: GiveStepRequest): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/step', request, { ...quiet, ...secret })).data
  },

  async setUpStep(id: string): Promise<BeginFactorResponse> {
    return (await http.post<BeginFactorResponse>('/identity/step/set-up', { id }, { ...quiet, ...secret })).data
  },

  // Proves again who is signed in, for a while
  async confirm(request: { password?: string; method?: StepMethod; code?: string }): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/confirm', request, secret)).data
  },

  async factors(): Promise<FactorsResponse> {
    return (await http.post<FactorsResponse>('/identity/factors/list', {})).data
  },

  // These throw confirm_needed unless confirm() was called lately
  async beginFactor(): Promise<BeginFactorResponse> {
    return (await http.post<BeginFactorResponse>('/identity/factors/begin', {}, secret)).data
  },

  async confirmFactor(request: { factorId: string; name?: string; code: string }): Promise<FactorsResponse> {
    return (await http.post<FactorsResponse>('/identity/factors/confirm', request, secret)).data
  },

  async renameFactor(factorId: string, name: string): Promise<FactorsResponse> {
    return (await http.post<FactorsResponse>('/identity/factors/rename', { factorId, name })).data
  },

  async removeFactor(factorId: string): Promise<FactorsResponse> {
    return (await http.post<FactorsResponse>('/identity/factors/remove', { factorId })).data
  },

  async newRecoveryCodes(): Promise<FactorsResponse> {
    return (await http.post<FactorsResponse>('/identity/factors/recovery-codes', {}, secret)).data
  },
}
