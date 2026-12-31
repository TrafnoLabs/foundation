// Posts that become work (forge 68n-1) and notes in the CRM (forge 68n-2, documentation/Nexus.md): what the
// panel reads and sends, the nexus.feedback.* calls, in the caller's own
// tenant with the post's named beside it; and which post the panel is open
// for. The panel is mounted once by the workbench: a guest has no tenant of
// their own to put work in, so the guest client has none, and the buttons
// that open it draw nothing there.

import { useSyncExternalStore } from 'react'
import { live } from '../live/LiveConnection.ts'

export type FeedbackStatus = 'open' | 'doing' | 'done' | 'closed'
export type FeedbackKind = '' | 'bug' | 'idea' | 'question'

export interface FeedbackTask {
  id: string
  title: string
  ref: string
  kind: FeedbackKind
  status: FeedbackStatus
  project: string
  reports: number
}

export interface FeedbackLink {
  item: string
  entity: string
  title: string
  ref: string
  kind: FeedbackKind
  status: FeedbackStatus
  mine: boolean
}

export interface FeedbackBoard {
  project: string
  name: string
  mayAdd: boolean
  mayChange: boolean
}

export interface FeedbackView {
  tasks: boolean
  space: string
  spaceName: string
  title: string
  kind: FeedbackKind
  board: FeedbackBoard | null
  projects: { id: string; name: string; purpose: string }[]
  links: FeedbackLink[]
  similar: FeedbackTask[]
  triage: FeedbackTriage
  proposal: FeedbackProposal | null
}

// The space's triage agent (forge 68n-3)
export interface FeedbackTriage {
  on: boolean
  tags: string[]
  instructions: string
  mayChange: boolean
}

// An earlier report it says a post repeats
export interface FeedbackDuplicate {
  where: 'task' | 'topic'
  id: string
  tenant?: string
  channel?: string
  title: string
  ref: string
  status: FeedbackStatus
  via: string
  same: boolean // false for one only related
  why: string
  mine: boolean
}

export interface FeedbackProposal {
  state: 'checking' | 'proposed' | 'accepted' | 'dismissed'
  title: string
  kind: FeedbackKind
  priority: string
  summary: string
  duplicates: FeedbackDuplicate[]
}

export interface FeedbackPost {
  message: string
  tenant?: string // the post's, when its page is in another than one's own
  into?: 'crm' | 'ticket' // the CRM's or the support desk's panel; the task one when left out
}

export interface CrmRef {
  id: string
  name: string
}

export interface CrmContact {
  id: string
  name: string
  email: string
  title: string
  company: CrmRef | null
  deals: CrmRef[]
  mayChange: boolean
}

export interface CrmNote {
  id: string
  contact: CrmRef | null
}

export interface CrmView {
  crm: boolean
  spaceName: string
  title: string
  excerpt: string
  poster: { name: string; email: string }
  contacts: CrmContact[]
  note: CrmNote | null
}

// A message as a ticket of one's own support desk (forge 60d-2)
export interface TicketView {
  support: boolean
  mayOpen: boolean
  member: boolean // of the channel, which a reply needs
  spaceName: string
  channel: string
  title: string
  excerpt: string
  poster: { name: string; email: string }
  teams: { id: string; name: string }[]
  ticket: FeedbackTicket | null
}

export interface FeedbackTicket {
  id: string
  ref: string
  title: string
  status: FeedbackStatus
}

// The id of the note a post is in the CRM of whoever adds it, as the
// server makes it (feedback.noteID)
export const crmNoteId = (post: FeedbackPost, own: string) => `fb${post.tenant || own}-${post.message}`

// ask makes a call that ends with one event and gives its data
async function ask<T>(call: string, post: FeedbackPost, args: object = {}, signal?: AbortSignal): Promise<T> {
  let out: T | undefined
  await live.call(`nexus.feedback.${call}`, { ...args, message: post.message, tenant: post.tenant }, (_, data) => { out = data as T }, signal)
  return out as T
}

export const Feedback = {
  look: (post: FeedbackPost, words: string, signal?: AbortSignal) => ask<FeedbackView>('look', post, { words }, signal),
  makeTask: (post: FeedbackPost, task: { project: string; title: string; kind: FeedbackKind; priority: string; summary?: string; also?: string[] }) => ask<FeedbackTask>('makeTask', post, task),
  linkTask: (post: FeedbackPost, item: string) => ask<FeedbackTask>('linkTask', post, { item }),
  unlink: (post: FeedbackPost, item: string) => ask<{ item: string }>('unlink', post, { item }),
  crmLook: (post: FeedbackPost, signal?: AbortSignal) => ask<CrmView>('crmLook', post, {}, signal),
  addToCrm: (post: FeedbackPost, note: { contact: string; deal: string; note: string; name: string }) => ask<CrmNote>('addToCrm', post, note),
  ticketLook: (post: FeedbackPost, signal?: AbortSignal) => ask<TicketView>('ticketLook', post, {}, signal),
  makeTicket: (post: FeedbackPost, ticket: { subject: string; team: string; priority: string; mine: boolean }) => ask<FeedbackTicket>('makeTicket', post, ticket),
  check: (post: FeedbackPost) => ask<FeedbackProposal>('check', post),
  dismiss: (post: FeedbackPost) => ask<{ message: string }>('dismiss', post),
  setTriage: (post: FeedbackPost, t: { on: boolean; tags: string[]; instructions: string }) => ask<FeedbackTriage>('setTriage', post, t),
  board: (post: FeedbackPost, project = '') => ask<FeedbackBoard>('board', post, { project }),
}

export const statusLabels: Record<FeedbackStatus, string> = { open: 'Open', doing: 'In progress', done: 'Done', closed: 'Closed' }
export const statusColors: Record<FeedbackStatus, 'info' | 'warning' | 'success' | 'default'> = { open: 'info', doing: 'warning', done: 'success', closed: 'default' }

// Which post the panel is open for, and whether a panel is mounted
let post: FeedbackPost | undefined
let hosts = 0
const listeners = new Set<() => void>()
const tell = () => listeners.forEach((l) => l())
const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => { listeners.delete(l) }
}

export function openFeedback(p: FeedbackPost | undefined) {
  post = p
  tell()
}

// holdFeedbackPanel marks a panel mounted until the returned function runs
export function holdFeedbackPanel(): () => void {
  hosts++
  tell()
  return () => {
    hosts--
    tell()
  }
}

export const useFeedbackPost = () => useSyncExternalStore(subscribe, () => post)
export const useFeedbackPanel = () => useSyncExternalStore(subscribe, () => hosts > 0)
