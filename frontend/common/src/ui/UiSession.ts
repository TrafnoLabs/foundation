// One UI session in the browser (documentation/ServerUI.md › Sessions): it
// opens a page over the live connection, keeps the tree the server sends
// and applies its patches, holds the page's local state (keystroke-level
// input that never round-trips), sends component events, and reopens the
// session (with the same id, so its view state comes back) after a
// reconnect.

import { live, newId } from '../live/LiveConnection.ts'
import { newTraceId } from '../services/http/trace.ts'
import { log } from '../logging/index.ts'
import { ClickWatch } from '../logging/vitals.ts'
import { viewerZone } from '../time/zone.ts'
import { formFactor as windowFormFactor, onFormFactor } from './formFactor.ts'
import type { FormFactor } from './formFactorRule.ts'
import { workspaces } from '../workspace/workspaceStore.ts'
import { WindowTag } from './windowTag.ts'
import { applyPatch, type UiAction, type UiNode, type UiOn, type UiPatch, type UiSubject } from './types.ts'

const logger = log.In('ui')

export interface UiSessionState {
  tree?: UiNode
  rev: number
  title?: string
  subject?: UiSubject
  // Drawn in its app's frame, which shows its title and presence
  framed?: boolean
  // Its viewer may ask where the page's nodes came from (forge 97c-1), and
  // has: each node then has its places as its src
  mayInspect?: boolean
  inspecting?: boolean
  // The page could not open, or a handler failed (handler is set)
  error?: { message: string; errorCode?: string; handler?: string }
  status: 'opening' | 'open' | 'closed'
}

// Local state: values by dotted path, for local.* bindings
export class LocalState {
  private values: Record<string, unknown> = {}
  private readonly listeners = new Set<() => void>()

  get(path: string): unknown {
    return this.values[path]
  }

  set(path: string, value: unknown) {
    if (this.values[path] === value) return
    this.values = { ...this.values, [path]: value }
    for (const l of this.listeners) l()
  }

  snapshot = () => this.values

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }
}

// A new session id, kept in the tab so a reload resumes the session
export function newSessionId(): string {
  return newId('ui')
}

// What a session that was closed while its tab stays (a remount that took
// longer than a moment, such as the workspace's layout arriving) had not
// sent yet, by its id: the session that follows it sends it, or a deep
// link's route is lost (forge 74f-1)
const unsent = new Map<string, { page: string; frames: Record<string, unknown>[] }>()

const windowTag = new WindowTag()

export class UiSession {
  // The tab's id, the same in every window showing its workspace
  readonly id: string
  // This window's own session of it, as the server knows it: two windows
  // sharing one would take it from each other (forge 099-071)
  private tag = windowTag.get()
  readonly page: string
  readonly params: unknown
  readonly local = new LocalState()
  private state: UiSessionState = { rev: 0, status: 'opening' }
  private readonly listeners = new Set<() => void>()
  private readonly offs: (() => void)[] = []
  private onActions?: (actions: UiAction[]) => void
  // Events sent while the connection was down or before the session was
  // open, sent once it has (re)opened
  private queued: Record<string, unknown>[] = []
  // How long a click waits for the change it makes (forge 72e-2)
  private readonly clicks: ClickWatch
  // The form factor the page is drawn for (forge 87a-1): the window's,
  // unless the session was opened for one (a phone preview)
  private formFactor: FormFactor
  private workspace = workspaces.get().current?.id
  // Asked where its nodes came from, and asked again when it is reopened
  private inspected = false
  // Nobody can see the page now, its tab behind another or its window
  // hidden (forge 099-113): what is read only when looked at waits
  private away = typeof document !== 'undefined' && document.visibilityState === 'hidden'
  private readonly formListeners = new Set<() => void>()
  // The tenant the page runs in when not the session's own (forge 68f-2:
  // the global tenant's spaces, opened by a Global spaces administrator)
  readonly tenant?: string

  constructor(id: string, page: string, params: unknown, opts: { formFactor?: FormFactor; tenant?: string } = {}) {
    this.id = id
    this.page = page
    this.params = params
    this.clicks = new ClickWatch(page.split('/')[0])
    this.tenant = opts.tenant
    this.formFactor = opts.formFactor ?? windowFormFactor()
    const left = unsent.get(id)
    unsent.delete(id)
    if (left?.page === page) this.queued = left.frames
    if (!opts.formFactor) {
      this.offs.push(
        onFormFactor(() => {
          this.formFactor = windowFormFactor()
          this.sendClient()
          for (const l of this.formListeners) l()
        }),
      )
    }
    this.offs.push(
      live.on('ui.tree', (f) => {
        if (f.session !== this.session) return
        if (f.stale) logger.With('session', this.id).debug('the tree changed under an event; showing the current one')
        this.set({
          tree: f.tree as UiNode,
          rev: Number(f.rev),
          title: f.title as string | undefined,
          subject: f.subject as UiSubject | undefined,
          framed: !!f.framed,
          mayInspect: !!f.mayInspect,
          inspecting: !!f.inspecting,
          status: 'open',
          error: undefined,
        })
        this.clicks.drew()
        const queued = this.queued
        this.queued = []
        for (const frame of queued) live.send({ ...frame, type: 'ui.event', session: this.session, rev: this.state.rev })
      }),
      live.on('ui.patch', (f) => {
        if (f.session !== this.session || !this.state.tree) return
        let tree = this.state.tree
        for (const p of (f.patches as UiPatch[]) ?? []) tree = applyPatch(tree, p)
        // A page whose heading follows its data sends a new title and subject
        const heading = f.title || f.subject ? { title: (f.title as string) || this.state.title, subject: (f.subject as UiSubject) ?? this.state.subject } : {}
        this.set({ ...this.state, ...heading, tree, rev: Number(f.rev) })
        this.clicks.drew()
        const actions = f.actions as UiAction[] | undefined
        if (actions?.length) this.onActions?.(actions)
      }),
      live.on('ui.error', (f) => {
        if (f.session !== this.session) return
        const error = { message: String(f.message), errorCode: f.errorCode as string | undefined, handler: f.handler as string | undefined }
        logger.With('session', this.id, 'errorCode', error.errorCode).warn('%s', error.message)
        if (error.errorCode === 'session_not_open' || error.errorCode === 'page_changed') {
          this.open() // the server lost it (a restart), or its app was upgraded: open it again
          return
        }
        if (error.errorCode === 'session_moved') {
          // A duplicated browser tab, which begins with this one's tag,
          // took the session: go on in a new one, where this one was
          this.tag = windowTag.renew(this.tag)
          this.open()
          return
        }
        this.set({ ...this.state, error, status: this.state.tree ? this.state.status : 'closed' })
        this.clicks.drew()
      }),
      live.on('ui.done', (f) => {
        if (f.session === this.session) this.clicks.done(f.trace)
      }),
      live.onReopen(() => this.open()),
      // Another workspace: the server reads it when a session opens
      workspaces.subscribe(() => {
        const id = workspaces.get().current?.id
        if (id === this.workspace) return
        this.workspace = id
        this.open()
      }),
    )
    this.open()
  }

  // What the browser says about itself and the page. The workspace the tab shows says
  // which Chronicles the AI the page starts may use (forge 16e-3)
  private client() {
    return { formFactor: this.formFactor, zone: viewerZone(), ...(this.workspace ? { workspace: this.workspace } : {}), ...(this.away ? { away: true } : {}) }
  }

  private get session(): string {
    return `${this.id}_${this.tag}`
  }

  private open() {
    live.send({ type: 'ui.open', session: this.session, tab: this.id, page: this.page, params: this.params ?? {}, client: this.client(), ...(this.inspected ? { inspect: true } : {}), trace: newTraceId(), ...(this.tenant ? { tenant: this.tenant } : {}) })
  }

  private sendClient() {
    live.send({ type: 'ui.client', session: this.session, client: this.client() })
  }

  // Says whether somebody can see the page now (useSeen)
  setSeen(seen: boolean) {
    if (this.away === !seen) return
    this.away = !seen
    this.sendClient()
  }

  getState = () => this.state

  // inspect asks the server to say of each node where it came from, or to
  // stop; it answers with the whole tree (forge 97c-1)
  inspect(on: boolean) {
    this.inspected = on
    live.send({ type: 'ui.inspect', session: this.session, on, trace: newTraceId() })
  }

  getFormFactor = () => this.formFactor

  subscribeFormFactor = (listener: () => void) => {
    this.formListeners.add(listener)
    return () => {
      this.formListeners.delete(listener)
    }
  }

  // Performs client actions as this session's host would: a hosted page
  // (an app's panel, forge 40f) hands its actions to the page hosting it
  perform(actions: UiAction[]) {
    if (actions.length) this.onActions?.(actions)
  }

  // Sets who performs the client actions handlers return (the hosting tab)
  setActionHandler(handler: ((actions: UiAction[]) => void) | undefined) {
    this.onActions = handler
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  private set(state: UiSessionState) {
    this.state = state
    for (const l of this.listeners) l()
  }

  // Dismisses a handler's error
  clearError() {
    this.set({ ...this.state, error: undefined })
  }

  // Sends a component event of the node at path, filling the payload's
  // local.* and event.* values
  emit(path: string[], on: UiOn, data: Record<string, unknown> = {}) {
    const payload: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(on.payload ?? {})) {
      if (typeof v === 'string' && v.startsWith('local.')) payload[k] = this.local.get(v.slice(6))
      else if (typeof v === 'string' && v.startsWith('event.')) payload[k] = data[v.slice(6)]
      else if (v === 'event') payload[k] = data
      else payload[k] = v
    }
    const trace = newTraceId()
    const frame = { type: 'ui.event', session: this.session, handler: on.handler, path, payload, rev: this.state.rev, trace }
    // a list asking for more rows is not what was clicked
    if (!on.handler.startsWith('window:')) this.clicks.made(trace)
    // Before its tree has come the server may not know the session: a deep
    // link's route would be lost (forge 72d-1)
    if (!this.state.tree || !live.send(frame)) this.queued.push(frame)
  }

  // Ends the session; forget (the tab was closed) drops it on the server
  close(forget: boolean) {
    for (const off of this.offs) off()
    if (forget) live.send({ type: 'ui.close', session: this.session })
    else if (this.queued.length) unsent.set(this.id, { page: this.page, frames: this.queued })
    this.set({ ...this.state, status: 'closed' })
  }
}
