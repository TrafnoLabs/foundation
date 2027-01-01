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

// One of the person's tenants: a connection works in any of them
export interface ProgramTenant {
  id: string
  name: string
  knowledge: boolean // it lets programs search
}

export interface LookResponse extends ResponseStatus {
  name: string
  where: string // which of its maker's products it is
  sendsTo: string // the host the approval goes back to
  tenants: ProgramTenant[]
  wideRoles: string[] // the person's roles over the whole deployment
}

export interface ApproveRequest extends ProgramAsk {
  allow: boolean
  tenantId: string
  changes: boolean // it may change things, not only look
  knowledge: boolean // it may search the person's Volumes and Chronicles, where a tenant lets programs
  wideRoles: boolean // it may use their roles over the whole deployment
}

// How one connection searches: the chat's RAG Search settings, for it alone
export interface ProgramSearch {
  preset: string
  lexicalSemantic: number
  chronicleLibrary: number
  topK: number // at most 20
  sources: Record<string, boolean> // library, chronicle, records
}

// Where a program keeps its own work without asking each time: a project of
// the Tasks app
export interface ProgramWork {
  tenantId: string
  project: string
}

// Where a program keeps what it learned and wrote without asking each time:
// under a Chronicle, and in a Library
export interface ProgramNotes {
  tenantId: string
  chronicle: string
  library: string
}

export interface ConnectedProgram {
  id: string
  name: string
  tenantId: string
  changes: boolean
  knowledge: boolean
  search: ProgramSearch | null // null is as the person's chat
  work: ProgramWork | null // null is nowhere: it asks for every change
  notes: ProgramNotes | null // null is nowhere
  withinTenant: boolean // without the person's roles over the whole deployment
  connectedAt: string // RFC 3339
  lastUsedAt?: string
}

export interface ListProgramsResponse extends ResponseStatus {
  programs: ConnectedProgram[]
  tenants: ProgramTenant[]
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

  // Allowing it may be answered with confirm_needed (useConfirmIdentity)
  async update(request: { id: string; knowledge: boolean }): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/programs/update', request)).data
  },

  // How it searches; null is as the person's chat
  async search(request: { id: string; search: ProgramSearch | null }): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/programs/search', request)).data
  },

  // Where it keeps its own work; null is nowhere. Letting it may be answered
  // with confirm_needed (useConfirmIdentity)
  async work(request: { id: string; work: ProgramWork | null }): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/programs/work', request)).data
  },

  // Where it keeps its notes, as work
  async notes(request: { id: string; notes: ProgramNotes | null }): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/programs/notes', request)).data
  },

  async disconnect(id: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/identity/programs/disconnect', { id })).data
  },
}
