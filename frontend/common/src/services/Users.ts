// Client for the backend user REST handlers
// (backend/features/identity/rest/userhandlers), for administrators.

import { http, type ResponseStatus } from './http/client.ts'
import type { User } from './Identity.ts'

export { ServiceError } from './http/client.ts'

// Wire DTOs mirroring backend/features/identity/rest/userdto

export interface UserSummary extends User {
  tenantIds: string[]
  secondStep?: boolean // has two-factor sign-in
}

export interface ListResponse extends ResponseStatus {
  users: UserSummary[]
}

export interface UserResponse extends ResponseStatus {
  user?: UserSummary
}

export interface CreateRequest {
  username: string
  displayName?: string
  email?: string
  password: string
  superAdmin: boolean
  tenantIds: string[] // at least one; each membership starts as Editor
}

// Only what is set changes. Granting or revoking Super Administrator,
// disabling, or a password ends the user's sessions.
export interface UpdateRequest {
  userId: string
  displayName?: string
  email?: string
  superAdmin?: boolean
  disabled?: boolean
  password?: string
}

// Somebody whose account is deleted, or who was asked by mail (forge 88k-9)
export interface Leaver {
  userId: string
  name?: string // empty once it is gone
  state: 'asked' | 'closed' | 'running' | 'done'
  askedAt: string
  removeAt: string // when it is removed, or the mailed link ends
  doneAt?: string
  step?: string // what is being removed
  error?: string // what is in the way; it is tried again
  onAsk?: boolean // an administrator had them asked
}

export interface LeaversResponse extends ResponseStatus {
  leavers: Leaver[]
}

export const Users = {
  async list(): Promise<ListResponse> {
    return (await http.post<ListResponse>('/identity/users/list', {})).data
  },

  async create(request: CreateRequest): Promise<UserResponse> {
    return (await http.post<UserResponse>('/identity/users/create', request)).data
  },

  async update(request: UpdateRequest): Promise<UserResponse> {
    return (await http.post<UserResponse>('/identity/users/update', request)).data
  },

  // Mails somebody who cannot sign in the link that deletes their account:
  // nothing happens until they say so there
  async askToLeave(userId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/users/ask-to-leave', { userId })).data
  },

  async leavers(): Promise<LeaversResponse> {
    return (await http.get<LeaversResponse>('/identity/users/leavers')).data
  },

  // Takes a person's second step away and signs them out; their next
  // sign-in sets up a new one. For a Super Administrator, never oneself
  async resetFactors(userId: string): Promise<UserResponse> {
    return (await http.post<UserResponse>('/identity/users/reset-factors', { userId })).data
  },
}
