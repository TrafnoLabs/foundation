// Client for the backend's connected programs
// (backend/features/identity/programs, forge 077e-1): a program such as
// Claude that a person let work in Axiom as them.

import { http, type ResponseStatus } from './http/client.ts'

// What a program sent the person to /connect with, as it came
export interface ProgramAsk {
  clientId: string
  redirectUri: string
  responseType: string
  state: string
  codeChallenge: string
  codeChallengeMethod: string
  resource: string
}

export interface LookResponse extends ResponseStatus {
  name: string
  where: string // which of its maker's products it is
  sendsTo: string // the host the approval goes back to
  tenants: { id: string; name: string }[] // those it may work in
}

export interface ApproveRequest extends ProgramAsk {
  allow: boolean
  tenantId: string
  changes: boolean // it may change things, not only look
}

export interface ConnectedProgram {
  id: string
  name: string
  tenantId: string
  changes: boolean
  connectedAt: string // RFC 3339
  lastUsedAt?: string
}

export interface ListProgramsResponse extends ResponseStatus {
  programs: ConnectedProgram[]
  enabled: boolean // the deployment lets people connect programs
  address?: string // where a program connects, while it does
}

export const Programs = {
  async look(ask: ProgramAsk): Promise<LookResponse> {
    return (await http.post<LookResponse>('/identity/programs/look', ask)).data
  },

  // Where to send the browser next, with the answer. It carries a code, so
  // DevTools does not keep it
  async approve(request: ApproveRequest): Promise<{ redirect: string }> {
    return (await http.post<{ redirect: string }>('/identity/programs/approve', request, { capture: false })).data
  },

  async list(): Promise<ListProgramsResponse> {
    return (await http.post<ListProgramsResponse>('/identity/programs/list', {})).data
  },

  async disconnect(id: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/programs/disconnect', { id })).data
  },
}
