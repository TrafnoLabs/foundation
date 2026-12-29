// Client for the backend tenant REST handlers
// (backend/features/identity/rest/tenanthandlers), for administrators.

import { API_BASE, http, type ResponseStatus } from './http/client.ts'
import type { Tenant, User } from './Identity.ts'

export { ServiceError } from './http/client.ts'

// Wire DTOs mirroring backend/features/identity/rest/tenantdto

export interface TenantSummary extends Tenant {
  members: number
  // Its suspensions, the last first, for whoever may suspend it (forge
  // 88k-5); one without liftedAt closes it now
  suspensions?: TenantSuspension[]
  sponsors?: boolean // its members have what a paid seat includes though nobody pays (forge 79b-2)
}

export interface TenantSuspension {
  why: string
  by?: string
  at: string
  liftedWhy?: string
  liftedBy?: string
  liftedAt?: string
}

export interface ListResponse extends ResponseStatus {
  tenants: TenantSummary[]
}

export interface TenantResponse extends ResponseStatus {
  tenant?: Tenant
}

// A member with the names of the roles they hold on the tenant
export interface Member extends User {
  roles: string[]
  // A guest of the tenant: never signs in there, talks to its bots (forge 26j-4a)
  guest?: boolean
  // Set for an account that helps the tenant until then, not a member (forge 77b-4)
  helpingUntil?: string
  // A member past the tenant's last seat, who stays (forge 79b-1)
  unseated?: boolean
}

// What a tenant's subscriptions hold for its members (forge 79b-1)
export interface TenantSeats {
  total: number
  taken: number
  personal?: boolean // each paid one includes a personal tenant (forge 79b-2)
}

// An account let into a tenant for a while to find a defect's cause (forge 77b-4)
export interface Help {
  userId: string
  roles: string[] // app roles beside Support, "<app>: <role>"
  since: string
  until: string
}

export interface HelpRequest {
  tenantId: string
  userId: string
  roleIds: string[]
  hours: number
  note?: string // why, for whose personal tenant it is
}

export interface HelpResponse extends ResponseStatus {
  help?: Help
  // A personal tenant: whose it is was asked, and it begins with their yes
  asked?: boolean
}

export interface HelpRole {
  id: string
  app: string
  name: string
  description?: string
}

export interface HelpingResponse extends ResponseStatus {
  helps: Help[]
  roles: HelpRole[] // what may be given; empty for who may not start help
  askedUntil?: string // whose personal tenant it is has been asked and not answered
}

export interface AddGuestResponse extends ResponseStatus {
  userId?: string
}

export interface MembersResponse extends ResponseStatus {
  users: Member[]
  seats?: TenantSeats // none: as many as there are
}

// Whom a tenant asks for two-factor sign-in (forge 88l-6)
export type TenantAsks = '' | 'administrators' | 'members'

export interface SecondFactorResponse extends ResponseStatus {
  for: TenantAsks
  from?: string // when opening the tenant begins to ask
  owner?: boolean // the caller may change it
  without?: string[] // user ids without a second step, for the Owner
}

// A deleted tenant (forge 88k-10): closed at once, it can be brought back
// until its data is removed
export interface TenantRemoval {
  tenantId: string
  name?: string // empty once its data is gone, or where it was never kept
  state: 'closed' | 'running' | 'done'
  people?: number
  deletedAt: string
  removeAt?: string // until when it is kept, while it is closed
  ordered?: boolean // somebody asked for its data to go now
  own?: boolean // the caller owned it or deleted it
  personal?: boolean // somebody's own: only they bring it back, and nobody else is told its name
  canRestore?: boolean
  canRemove?: boolean
  step?: string // what is being removed, and what is in the way: for a Super Administrator
  problem?: string
  doneAt?: string
}

export interface TenantRemovalsResponse extends ResponseStatus {
  removals: TenantRemoval[]
  all?: boolean // everybody's, for a Super Administrator; else the caller's own
}

// A copy of what is in a tenant, for the person who asked alone (forge
// 88k-11): what they made themselves, or everything they may read
export interface TenantExport {
  id: string
  tenantId: string
  tenant?: string // none once it was deleted
  mine?: boolean
  state: 'waiting' | 'running' | 'ready' | 'failed'
  step?: string // what is being written
  size?: number
  error?: string
  askedAt: string
  until?: string // when a ready one is dropped
  parting?: boolean // made when the caller left a personal tenant (forge 79a-4)
}

export interface TenantExportResponse extends ResponseStatus {
  export?: TenantExport
}

export interface TenantExportsResponse extends ResponseStatus {
  exports: TenantExport[]
}

// Personal tenants (forge 79a-1). A question is asked of a person: to agree
// that a tenant they are in becomes the asker's own ('turn'), to join one
// ('join'), to take one over ('own'), or to let somebody help in theirs
// ('help', forge 79a-2).
export type QuestionKind = 'turn' | 'join' | 'own' | 'help'

export interface PersonalPerson {
  userId: string
  name: string
  owner?: boolean
  mine?: boolean // whose it is
}

export interface PersonalQuestion {
  id: string
  kind: QuestionKind
  name: string
  state: 'waiting' | 'yes' | 'no'
  expires: string
}

// Somebody let into a personal tenant to help, now or before
export interface PersonalHelp {
  userId: string
  name: string
  since: string
  until: string // when it ended, once over
  over?: boolean
}

// One of the caller's tenants
export interface Side extends Tenant {
  mine?: boolean // the caller's own personal tenant
  owner?: boolean
  people: PersonalPerson[]
  questions: PersonalQuestion[]
  helps: PersonalHelp[]
  problems: { code: string; text: string }[] // what stops it from becoming personal
  cannotLeave?: string // why, when the caller may not leave it
  closesAt?: string // when a personal one closes, unless its person keeps it (forge 79a-4)
}

// A question the caller is asked
export interface Question {
  id: string
  kind: QuestionKind
  tenantId: string
  tenant: string
  from: string
  people: string[]
  expires: string
  // Who would be let in to help, for how long and why
  helper?: string
  hours?: number
  note?: string
}

export interface MySidesResponse extends ResponseStatus {
  sides: Side[]
  questions: Question[]
  mayMake?: boolean // the caller may make a new personal tenant
  off?: boolean // no more personal tenants are made on this server
  most: number // people in one at most
  sponsored?: boolean // a business pays for the caller, so one of their own costs nothing (forge 79b-2)
  offer?: boolean // and they have not answered yet that they may have one
}

export interface MakePersonalResponse extends ResponseStatus {
  tenant?: Tenant
  waiting?: string[] // who has still to say yes
  covered?: boolean // the Personal plan may be installed in it (forge 79b-2)
}

export const Tenants = {
  async list(): Promise<ListResponse> {
    return (await http.post<ListResponse>('/identity/tenants/list', {})).data
  },

  async create(name: string): Promise<TenantResponse> {
    return (await http.post<TenantResponse>('/identity/tenants/create', { name })).data
  },

  async rename(tenantId: string, name: string): Promise<TenantResponse> {
    return (await http.post<TenantResponse>('/identity/tenants/rename', { tenantId, name })).data
  },

  // Closes a tenant at once and signs everybody out of it; it can be
  // brought back for 60 days. The default tenant cannot be deleted.
  async delete(tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/delete', { tenantId })).data
  },

  async removals(): Promise<TenantRemovalsResponse> {
    return (await http.post<TenantRemovalsResponse>('/identity/removals/list', {})).data
  },

  // Closes a tenant until it is lifted, leaving all in it (forge 88k-5). Its
  // Owners are mailed, with why.
  async suspend(tenantId: string, why: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/suspend', { tenantId, why })).data
  },

  async lift(tenantId: string, why: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/lift', { tenantId, why })).data
  },

  async restore(tenantId: string): Promise<TenantResponse> {
    return (await http.post<TenantResponse>('/identity/removals/restore', { tenantId })).data
  },

  // Removes a deleted tenant's data without waiting; 403 confirm_needed
  // until the caller confirmed who they are
  async removeNow(tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/removals/now', { tenantId })).data
  },

  // Asks for a copy; 403 confirm_needed until the caller confirmed who they are
  async export(tenantId: string, mine: boolean): Promise<TenantExportResponse> {
    return (await http.post<TenantExportResponse>('/identity/exports/ask', { tenantId, mine })).data
  },

  async exports(): Promise<TenantExportsResponse> {
    return (await http.get<TenantExportsResponse>('/identity/exports')).data
  },

  exportUrl(id: string): string {
    return `${API_BASE}/identity/exports/${id}/file`
  },

  async members(tenantId: string): Promise<MembersResponse> {
    return (await http.post<MembersResponse>('/identity/tenants/members', { tenantId })).data
  },

  // Reads it, or sets it when whom is given, which only the Owner may
  async secondFactor(tenantId: string, whom?: TenantAsks): Promise<SecondFactorResponse> {
    return (await http.post<SecondFactorResponse>('/identity/tenants/second-factor', { tenantId, for: whom })).data
  },

  async addMember(tenantId: string, userId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/add-member', { tenantId, userId })).data
  },

  // Adds a guest by email: they never sign in here and hold no role until one is granted (forge 26j-4a)
  async addGuest(tenantId: string, email: string, name: string): Promise<AddGuestResponse> {
    return (await http.post<AddGuestResponse>('/identity/tenants/add-guest', { tenantId, email, name })).data
  },

  async removeMember(tenantId: string, userId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/remove-member', { tenantId, userId })).data
  },

  async help(request: HelpRequest): Promise<HelpResponse> {
    return (await http.post<HelpResponse>('/identity/tenants/help', request)).data
  },

  async endHelp(tenantId: string, userId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/end-help', { tenantId, userId })).data
  },

  async helping(tenantId: string): Promise<HelpingResponse> {
    return (await http.post<HelpingResponse>('/identity/tenants/helping', { tenantId })).data
  },

  // The caller's tenants and what they are asked (forge 79a-1)
  async mine(): Promise<MySidesResponse> {
    return (await http.get<MySidesResponse>('/identity/tenants/mine')).data
  },

  // Makes a tenant of the caller's their own, or a new one when none is named
  async makePersonal(tenantId?: string, name?: string): Promise<MakePersonalResponse> {
    return (await http.post<MakePersonalResponse>('/identity/tenants/make-personal', { tenantId, name })).data
  },

  // Not now, to being told that they may have one
  async laterPersonal(): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/later-personal', {})).data
  },

  // Gives a tenant's members what a paid seat includes, or stops it
  async sponsor(tenantId: string, on: boolean): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/sponsor', { tenantId, on })).data
  },

  // Asks somebody in by their username, or mails a link to an address. The
  // answer is the same whether or not anybody has it
  async ask(tenantId: string, who: { username: string } | { email: string }): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/ask', { tenantId, ...who })).data
  },

  async handOver(tenantId: string, userId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/hand-over', { tenantId, userId })).data
  },

  async answer(questionId: string, yes: boolean): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/answer', { questionId, yes })).data
  },

  async withdraw(questionId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/withdraw', { questionId })).data
  },

  async leave(tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/leave', { tenantId })).data
  },

  // Closes the caller's personal tenant: at once when they are alone in it,
  // else on `closesAt`, which the others are told (forge 79a-4)
  async closePersonal(tenantId: string): Promise<ResponseStatus & { closesAt?: string }> {
    return (await http.post<ResponseStatus & { closesAt?: string }>('/identity/tenants/close-personal', { tenantId })).data
  },

  async keepPersonal(tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/tenants/keep-personal', { tenantId })).data
  },
}
