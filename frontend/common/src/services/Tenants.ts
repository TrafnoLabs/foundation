// Client for the backend tenant REST handlers
// (backend/features/identity/rest/tenanthandlers), for administrators.

import { http, type ResponseStatus } from './http/client.ts'
import type { Tenant, User } from './Identity.ts'

export { ServiceError } from './http/client.ts'

// Wire DTOs mirroring backend/features/identity/rest/tenantdto

export interface TenantSummary extends Tenant {
  members: number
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
}

export interface HelpResponse extends ResponseStatus {
  help?: Help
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
}

export interface AddGuestResponse extends ResponseStatus {
  userId?: string
}

export interface MembersResponse extends ResponseStatus {
  users: Member[]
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
  canRestore?: boolean
  step?: string // what is being removed, and what is in the way: for a Super Administrator
  problem?: string
  doneAt?: string
}

export interface TenantRemovalsResponse extends ResponseStatus {
  removals: TenantRemoval[]
  all?: boolean // everybody's, for a Super Administrator; else the caller's own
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

  async restore(tenantId: string): Promise<TenantResponse> {
    return (await http.post<TenantResponse>('/identity/removals/restore', { tenantId })).data
  },

  // Removes a deleted tenant's data without waiting; 403 confirm_needed
  // until the caller confirmed who they are
  async removeNow(tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/removals/now', { tenantId })).data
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
}
