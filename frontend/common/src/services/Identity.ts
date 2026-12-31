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
  personal?: boolean // a person's own rather than a business's (forge 79a-1)
}

export interface Account {
  user: User
  tenantId: string // the active tenant
  tenants: Tenant[]
  lostUntil?: string // somebody gets in without the second step then, unless it is stopped (forge 88l-6)
  asks?: number // questions waiting in Account › Tenants (forge 79a-1)
  agreement?: Agreement // to be accepted before anything else (forge 88n)
}

// The server's license agreement; text is Markdown
export interface Agreement {
  version: number
  title: string
  text: string
  hash: string
}

export interface AgreementResponse extends ResponseStatus {
  agreement?: Agreement // none while the server has none
  acceptedAt?: string
}

export interface StatusResponse extends ResponseStatus {
  singleUser: boolean // no accounts yet: no sign-in, and setup is available
  signedIn: boolean
  account?: Account
  passkeyHost?: string // the host whose pages may use passkeys
}

// A tenant the person alone owns: it is handed to somebody, or goes with
// their account (forge 88k-9)
export interface HeldTenant {
  id: string
  name: string
  people: number // the others in it
  personal?: boolean
  paid?: boolean // a subscription has to be ended first
  stays?: boolean // it cannot be deleted, so somebody else has to own it
}

export interface LeavingResponse extends ResponseStatus {
  does?: 'confirm' | 'undo' // what a mailed link is for
  until?: string // when what is theirs is removed, or the link ends
  name?: string // the username, by a link
  guest?: boolean // a guest's, who signs in with a code where their spaces are
  lastAdmin?: boolean // nobody else is Super Administrator
  tenants: HeldTenant[]
}

export interface SessionResponse extends ResponseStatus {
  expiresAt?: string // RFC 3339: when the access token expires
  account?: Account // when it changed
  lostUntil?: string // as in Account, from refresh()
  step?: Step // no session yet: the password was right, and this comes next
  codes?: string[] // recovery codes just made, given this once
}

// address is a code mailed to the private address, asked for once after
// somebody else changed how the account signs in (forge 79a-3)
export type StepMethod = 'app' | 'recovery' | 'passkey' | 'address'

// What a passkey is asked for (forge 88l-5)
export type PasskeyFor = 'add' | 'step' | 'confirm' | 'sign-in'

// An authenticator's answer to the question asked: a credential whose bytes
// are base64url
export interface PasskeyAnswer {
  asked: string
  answer: Record<string, unknown>
}

export interface AskPasskeyResponse extends ResponseStatus {
  asked: string
  options: Record<string, unknown> // for navigator.credentials
}

// A sign-in's second step (forge 88l-2). setUp is an account that must set
// up a method before it opens.
export interface Step {
  id: string
  methods: StepMethod[]
  setUp?: boolean
  forTenant?: string // the tenant that asks to set one up, when it is the only reason
  elsewhere?: Tenant[] // the person's tenants that do not ask
}

// What a link to get back in does, and when the wait ends (forge 88l-6)
export interface LostResponse extends ResponseStatus {
  does?: 'start' | 'waiting' | 'return' | 'stop' | 'setsPassword'
  until?: string
  username?: string // whose password setsPassword sets
}

// The address only its person is shown, which opens their personal tenant
// (forge 79a-3)
export interface PrivateAddressResponse extends ResponseStatus {
  address?: string
  since?: string
  pending?: string // waits for its code
}

export interface GiveStepRequest {
  id: string
  method?: StepMethod
  code?: string
  asked?: string // a passkey's answer
  answer?: Record<string, unknown>
  factorId?: string // the method being set up
  name?: string
}

// A way to pass the second step
export interface Factor {
  id: string
  kind: 'app' | 'passkey'
  name: string
  addedAt?: string
  lastUsedAt?: string
  synced?: boolean // a passkey its maker copies to the person's other devices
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
  askedBy?: { name: string; from: string }[] // tenants that ask for it, and from when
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

  // The license agreement, to read again, and when the person accepted it
  async agreement(): Promise<AgreementResponse> {
    return (await http.get<AgreementResponse>('/identity/agreement')).data
  },

  // Accepts the words shown; 409 agreement_changed when there are newer ones
  async acceptAgreement({ version, hash }: Agreement): Promise<AgreementResponse> {
    return (await http.post<AgreementResponse>('/identity/agreement/accept', { version, hash })).data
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

  // The person of a sign-in lost their second step: they are mailed a link
  async loseStep(id: string): Promise<LostResponse> {
    return (await http.post<LostResponse>('/identity/step/lost', { id }, { ...quiet, ...secret })).data
  },

  // Looks at a mailed link, begins the wait or stops it; stop without a token
  // is the signed-in person's
  async lost(what: 'look' | 'start' | 'stop', token?: string): Promise<LostResponse> {
    return (await http.post<LostResponse>('/identity/lost', { do: what, token }, { ...(token === undefined ? {} : quiet), ...secret })).data
  },

  async returnLost(token: string, password: string): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/lost/return', { token, password }, { ...quiet, ...secret })).data
  },

  // What the person has to settle before they can delete their account
  async leaving(): Promise<LeavingResponse> {
    return (await http.get<LeavingResponse>('/identity/leaving')).data
  },

  // Deletes the person's account, with the tenants of theirs named: closed
  // at once, and removed after seven days. 403 confirm_needed first
  async leave(tenants: string[]): Promise<LeavingResponse> {
    return (await http.post<LeavingResponse>('/identity/leave', { with: tenants })).data
  },

  // What a mailed link does, and doing it
  async leavingLink(token: string, what: 'look' | 'confirm' | 'undo', tenants?: string[]): Promise<LeavingResponse> {
    return (await http.post<LeavingResponse>('/identity/leaving/link', { token, do: what, with: tenants }, { ...quiet, ...secret })).data
  },

  // Brings a deleted account back, for whom login answered account_closing
  async comeBack(username: string, password: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/come-back', { username, password }, { ...quiet, ...secret })).data
  },

  // Mails the code a step with the method address asks for, and says where to
  async mailStep(id: string): Promise<ResponseStatus & { address?: string }> {
    return (await http.post<ResponseStatus & { address?: string }>('/identity/step/mail', { id }, { ...quiet, ...secret })).data
  },

  // The answer is the same whether or not a link is mailed
  async forgotPassword(username: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/password/forgot', { username }, quiet)).data
  },

  async newPassword(token: string, password: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/password/new', { token, password }, { ...quiet, ...secret })).data
  },

  async privateAddress(): Promise<PrivateAddressResponse> {
    return (await http.post<PrivateAddressResponse>('/identity/private-address', {}, secret)).data
  },

  // Mails a code to it; mine says that nobody else reads the account's own.
  // Throws confirm_needed as the factors' changes do
  async giveAddress(address: string, mine = false): Promise<PrivateAddressResponse> {
    return (await http.post<PrivateAddressResponse>('/identity/private-address/give', { address, mine }, secret)).data
  },

  async confirmAddress(code: string): Promise<PrivateAddressResponse> {
    return (await http.post<PrivateAddressResponse>('/identity/private-address/confirm', { code }, secret)).data
  },

  // Proves again who is signed in, for a while
  async confirm(request: { password?: string; method?: StepMethod; code?: string } & Partial<PasskeyAnswer>): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/confirm', request, secret)).data
  },

  // The question for the browser's authenticator; stepId with 'step'
  async askPasskey(about: PasskeyFor, stepId?: string): Promise<AskPasskeyResponse> {
    return (await http.post<AskPasskeyResponse>('/identity/passkeys/ask', { for: about, stepId }, { ...(about === 'sign-in' || about === 'step' ? quiet : {}), ...secret })).data
  },

  // Signs in with a passkey alone, whose device checked the person
  async passkeySignIn(key: PasskeyAnswer): Promise<SessionResponse> {
    return (await http.post<SessionResponse>('/identity/passkeys/sign-in', key, { ...quiet, ...secret })).data
  },

  async addPasskey(name: string, key: PasskeyAnswer): Promise<FactorsResponse> {
    return (await http.post<FactorsResponse>('/identity/passkeys/add', { name, ...key }, secret)).data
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
