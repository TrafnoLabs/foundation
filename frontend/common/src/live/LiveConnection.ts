// The live connection (documentation/Live.md): one WebSocket per browser
// window at /api/v1/live, carrying commands, subscriptions, presence, calls
// and the frames of server extensions (UI sessions, collaboration rooms).
// It reconnects with backoff, resends unacknowledged commands (the server
// drops duplicates by id), resubscribes each query after its last position
// and tells its listeners, so UI sessions and rooms reopen.

import { API_BASE, http, ServiceError } from '../services/http/client.ts'
import { newTraceId } from '../services/http/trace.ts'
import { log } from '../logging/index.ts'
import { recordFrame } from './frames.ts'
import { counted, took } from '../logging/vitals.ts'
import { OwnConnections } from './ownConnections.ts'

const logger = log.In('live')

// How far a subscription has seen, as a sequence per stream
export type Position = Record<string, number>

export interface Problem {
  code?: string // the rejection's error code when not command_rejected, e.g. record_changed
  path?: string
  message: string
  fix?: string
}

export interface Ack {
  id: string
  stream: string
  target?: string // the target's id, when the command made it (sent without one)
  seq: number
  duplicate?: boolean
  request?: string // the request the operation log keeps it under
}

// What a command is sent for (forge 06a): request groups the commands of
// one gesture or chat round (each is its own when left out), and app is
// the app it was made for, which logs an op on a part no app owns under it
export interface CommandOptions {
  request?: string
  app?: string
  // branch: the branch of app the command changes, the part's draft there
  // (forge 19a); main when left out
  branch?: string
  // secret: the args' secrets (a connection's, forge 07c) are not recorded
  // in DevTools' Live tab; the server seals them before anything stores them
  secret?: boolean
  // tenant: the tenant it runs in (forge 68g-1: on a guest's connection
  // every frame names one); the session's own when left out
  tenant?: string
}

// Where a connection goes (forge 68g-1): the guest client's is
// /guest/live, its probe of a refused upgrade /guest/status
export interface LiveEndpoint {
  path: string // under API_BASE, /live by default
  probe: string // an authenticated GET telling a refused upgrade from a server that is down
}

// Frames whose args.secrets are recorded only as set
const secretFrames = new WeakSet<Frame>()

function redacted(frame: Frame): string {
  const args = (frame.args ?? {}) as Record<string, unknown>
  const secrets = args.secrets as Record<string, unknown> | undefined
  if (!secrets) return JSON.stringify(frame)
  const hidden: Record<string, unknown> = {}
  for (const [k, v] of Object.entries(secrets)) hidden[k] = v ? '•••' : v
  return JSON.stringify({ ...frame, args: { ...args, secrets: hidden } })
}

// A change to a query's result: replace, upsert or remove a key, or reached
// (nothing changed, but the subscription has reached the change's
// position). With list, the change is to the ordered list at that key of
// the result, and key names the item: insert (value at index), update
// (value at from), move (the item at from taken out and value put at index)
// or remove (the item at from)
export interface Delta {
  op: 'replace' | 'upsert' | 'remove' | 'reached' | 'insert' | 'update' | 'move'
  key?: string
  value?: unknown
  list?: string
  index?: number
  from?: number
}

export interface SubscriptionHandlers {
  onSnapshot(data: unknown, pos: Position): void
  onChange(delta: Delta, pos: Position): void
  // A query that is not there yet, or not for this person yet, may still
  // give its snapshot after this: see askAgain
  onError?(error: ServiceError): void
}

// A command the server rejected, with what was wrong
export class CommandRejected extends ServiceError {
  readonly problems: Problem[]
  constructor(status: number, message: string, errorCode: string | undefined, problems: Problem[]) {
    super(status, message, errorCode)
    this.name = 'CommandRejected'
    this.problems = problems
  }
}

export type LiveStatus = 'connecting' | 'open' | 'offline'

export interface Hello {
  connection: string
  userId: string
  color: string
}

type Frame = { type: string } & Record<string, unknown>

interface PendingCommand {
  frame: Frame
  resolve(ack: Ack): void
  reject(err: Error): void
}

interface Subscription {
  query: string
  params: unknown
  tenant?: string
  pos: Position
  handlers: SubscriptionHandlers
  refused?: boolean // the server had no such query, or not for this person
}

interface Call {
  onEvent(event: string, data: unknown): void
  resolve(): void
  reject(err: Error): void
}

const pingEvery = 20_000
const pongWithin = 10_000

let counter = 0
// An id unique in this window: commands, subscriptions and calls
export function newId(prefix = ''): string {
  counter++
  return `${prefix}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}${counter.toString(36)}`
}

export class LiveConnection {
  private socket?: WebSocket
  private attempts = 0
  private retry?: ReturnType<typeof setTimeout>
  private pinger?: ReturnType<typeof setInterval>
  private lastPong = 0
  private pinged?: number // when the ping not answered yet was sent (forge 72e-2)
  private broke?: number // when the connection was lost
  private heard = 0 // when anything last arrived
  private status: LiveStatus = 'offline'
  private hello?: Hello
  private readonly own = new OwnConnections()
  private started = false
  private readonly commands = new Map<string, PendingCommand>() // in the order sent
  private readonly subs = new Map<string, Subscription>()
  private readonly calls = new Map<string, Call>()
  private secretCalls = new Set<string>()
  private readonly presence = new Map<string, unknown>()
  // by presenceKey (the tenant and the object)
  // holdPresence's holders: presenceKey → holder → its state
  private readonly presenceHolders = new Map<string, Map<string, Record<string, unknown>>>()
  private readonly frameListeners = new Map<string, Set<(frame: Frame) => void>>()
  private readonly openListeners = new Set<() => void>()
  private readonly statusListeners = new Set<() => void>()
  private readonly channels = new Map<number, (payload: Uint8Array) => void>()
  private nextChannel = 1
  private readonly inFlight = new Set<Promise<unknown>>()
  private gestureRequest?: string
  private endpoint: LiveEndpoint = { path: '/live', probe: '/authz/me' }

  constructor() {
    // From the start, not from the first use: the sign-in page never opens
    // a connection, and hands on what the page before it left
    window.addEventListener('pagehide', () => this.own.leave())
    window.addEventListener('pageshow', () => this.own.take())
  }

  // Points the connection elsewhere before its first use (forge 68g-1:
  // the guest client's /guest/live)
  configure(endpoint: LiveEndpoint) {
    if (this.started) throw new Error('the live connection is already open')
    this.endpoint = endpoint
  }

  // Opens the socket on first use
  private start() {
    if (this.started) return
    this.started = true
    this.connect()
    window.addEventListener('online', () => this.reconnectNow())
  }

  getStatus(): LiveStatus {
    return this.status
  }

  getHello(): Hello | undefined {
    return this.hello
  }

  // Whether a connection in a presence list is this window's: the one it has
  // now, or one it had, whose presence is not cleared yet (forge 099-061)
  isMine(connection: string): boolean {
    return this.own.has(connection)
  }

  onStatus(listener: () => void): () => void {
    this.statusListeners.add(listener)
    return () => this.statusListeners.delete(listener)
  }

  // Called each time the connection opens again after a drop, once the
  // commands and subscriptions are resent
  onReopen(listener: () => void): () => void {
    this.openListeners.add(listener)
    return () => this.openListeners.delete(listener)
  }

  // Receives the server frames of one type (ui.tree, collab.closed, …)
  on(type: string, listener: (frame: Frame) => void): () => void {
    this.start()
    let set = this.frameListeners.get(type)
    if (!set) this.frameListeners.set(type, (set = new Set()))
    set.add(listener)
    return () => set.delete(listener)
  }

  // Sends a frame now if open; frames are not queued, so extensions resend
  // what they need from onReopen
  send(frame: Frame): boolean {
    this.start()
    if (this.socket?.readyState !== WebSocket.OPEN) return false
    const text = JSON.stringify(frame)
    recordFrame('out', frame.type, secretFrames.has(frame) ? redacted(frame) : text)
    this.socket.send(text)
    return true
  }

  // Sends a command; resolves with its ack once committed (or when there
  // was nothing to commit), rejects with CommandRejected. While offline it
  // waits, and it is resent until acknowledged.
  command(command: string, target: string, args?: unknown, options?: CommandOptions): Promise<Ack> {
    const id = newId('c')
    const request = options?.request ?? this.gestureRequest
    const frame: Frame = { type: 'command', id, command, target, args, request, app: options?.app, branch: options?.branch || undefined, tenant: options?.tenant || undefined, trace: newTraceId() }
    if (options?.secret) secretFrames.add(frame)
    const p = new Promise<Ack>((resolve, reject) => {
      this.commands.set(id, { frame, resolve, reject })
      this.send(frame)
    })
    this.inFlight.add(p)
    const done = () => this.inFlight.delete(p)
    p.then(done, done)
    return p
  }

  // Runs fn as one gesture (forge 06b): every command it sends, before it
  // returns, is one request, which one Undo reverses. A gesture inside
  // another joins it. Commands sent after an await are not in it: pass
  // the request it gives fn in their options.
  gesture<T>(fn: (request: string) => T): T {
    if (this.gestureRequest) return fn(this.gestureRequest)
    const request = newId('g-')
    this.gestureRequest = request
    try {
      return fn(request)
    } finally {
      this.gestureRequest = undefined
    }
  }

  // Resolves once every command sent so far is acknowledged or refused, so
  // an undo reaches them
  async settled(): Promise<void> {
    await Promise.allSettled([...this.inFlight])
  }

  // Opens a query; the handlers get its snapshot and changes until the
  // returned function closes it. A reconnect resumes it after its position.
  // tenant names the tenant it runs in (forge 68g-1), the session's own
  // when left out.
  subscribe(query: string, params: unknown, handlers: SubscriptionHandlers, tenant?: string): () => void {
    const sub = newId('s')
    this.subs.set(sub, { query, params, pos: {}, handlers, tenant: tenant || undefined })
    this.send({ type: 'subscribe', sub, query, params, tenant: tenant || undefined, trace: newTraceId() })
    return () => {
      if (this.subs.delete(sub)) this.send({ type: 'unsubscribe', sub })
    }
  }

  // Opens the queries again that the server refused: an app that was just
  // installed or updated may have them now, or the person may now read
  // them. A window open since before would else miss them until it is loaded
  // again (forge 099-172).
  askAgain() {
    for (const [sub, s] of this.subs) {
      if (s.refused) this.send({ type: 'subscribe', sub, query: s.query, params: s.params, tenant: s.tenant, trace: newTraceId() })
    }
  }

  // Sets this window's presence in an object ("<type>.<id>"); undefined
  // leaves it; tenant names another tenant's object (a guest's frames
  // always do, forge 68g-2)
  setPresence(object: string, state: unknown, tenant?: string) {
    const key = presenceKey(object, tenant)
    if (state === undefined) {
      this.presence.delete(key)
      this.send({ type: 'presence', object, leave: true, tenant: tenant || undefined })
      return
    }
    this.presence.set(key, state)
    this.send({ type: 'presence', object, state, tenant: tenant || undefined })
  }

  // Holds this window's presence in an object for one part of the page
  // (forge 07o): several holders of one object share it, its state their
  // states merged, and the window leaves it when the last is released. A
  // presence.avatars bar and an editor saying "typing" can both be there.
  holdPresence(object: string, state: Record<string, unknown> = {}, tenant?: string): { update(state: Record<string, unknown>): void; release(): void } {
    const key = newId('p')
    const where = presenceKey(object, tenant)
    let holders = this.presenceHolders.get(where)
    if (!holders) {
      holders = new Map()
      this.presenceHolders.set(where, holders)
    }
    const send = () => {
      const all = this.presenceHolders.get(where)
      if (!all || all.size === 0) return
      this.setPresence(object, Object.assign({}, ...all.values()), tenant)
    }
    holders.set(key, state)
    send()
    return {
      update: (s) => {
        const all = this.presenceHolders.get(where)
        if (!all?.has(key) || JSON.stringify(all.get(key)) === JSON.stringify(s)) return
        all.set(key, s)
        send()
      },
      release: () => {
        const all = this.presenceHolders.get(where)
        if (!all?.delete(key)) return
        if (all.size === 0) {
          this.presenceHolders.delete(where)
          this.setPresence(object, undefined, tenant)
        } else send()
      },
    }
  }

  // Runs a call, giving each event to onEvent, until it ends; aborting
  // cancels it. A connection lost mid-call fails it with status 0. tenant
  // names the tenant it runs in (a guest's, forge 68g-2). secret is for a
  // call that answers with one (a mailbox's device password, forge 23h-4):
  // DevTools' Live tab records that it answered, never what, and args'
  // secrets only as set.
  call(call: string, args: unknown, onEvent: (event: string, data: unknown) => void, signal?: AbortSignal, tenant?: string, secret = false): Promise<void> {
    const id = newId('k')
    if (secret) this.secretCalls.add(id)
    return new Promise<void>((resolve, reject) => {
      if (signal?.aborted) {
        reject(new DOMException('aborted', 'AbortError'))
        return
      }
      const start = () => {
        const frame: Frame = { type: 'call', id, call, args, tenant: tenant || undefined, trace: newTraceId() }
        if (secret) secretFrames.add(frame)
        return this.send(frame)
      }
      const send = () => {
        if (!start()) {
          // Not open yet: start it once the connection opens
          const off = this.onReopen(() => {
            off()
            if (this.calls.has(id)) start()
          })
        }
      }
      this.calls.set(id, { onEvent, resolve, reject })
      signal?.addEventListener('abort', () => {
        if (this.calls.delete(id)) {
          this.send({ type: 'cancel', id })
          reject(new DOMException('aborted', 'AbortError'))
        }
      })
      send()
    })
  }

  // A binary channel for an extension (a collaboration room)
  openChannel(onMessage: (payload: Uint8Array) => void): { id: number; send(payload: Uint8Array): void; close(): void } {
    this.start()
    const id = this.nextChannel++
    this.channels.set(id, onMessage)
    return {
      id,
      send: (payload) => {
        if (this.socket?.readyState !== WebSocket.OPEN) return
        const msg = new Uint8Array(4 + payload.length)
        new DataView(msg.buffer).setUint32(0, id)
        msg.set(payload, 4)
        recordFrame('out', 'binary', msg)
        this.socket.send(msg)
      },
      close: () => this.channels.delete(id),
    }
  }

  private setStatus(status: LiveStatus) {
    if (this.status === status) return
    this.status = status
    for (const l of this.statusListeners) l()
  }

  private url(): string {
    const url = new URL(`${API_BASE}${this.endpoint.path}`, window.location.href)
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
    return url.toString()
  }

  // Asks the server for a sign of life now, and connects now rather than
  // after the backoff when the connection is gone (forge 23d-7b: a planned
  // pause); lastHeard tells whether it answered
  probe() {
    if (!this.started) return
    if (this.socket) this.sendPing()
    else this.reconnectNow()
  }

  // When the server last said anything, in this computer's time
  lastHeard(): number {
    return this.heard
  }

  private reconnectNow() {
    if (this.socket) return
    clearTimeout(this.retry)
    this.attempts = 0
    this.connect()
  }

  private connect() {
    this.setStatus('connecting')
    const socket = new WebSocket(this.url())
    socket.binaryType = 'arraybuffer'
    this.socket = socket
    let opened = false

    socket.onopen = () => {
      opened = true
      if (this.broke !== undefined) took('return', this.broke)
      this.broke = this.pinged = undefined
      this.attempts = 0
      this.lastPong = this.heard = Date.now()
      this.setStatus('open')
      logger.Tags('socket').debug('connected')
      this.resume()
      this.pinger = setInterval(() => this.ping(), pingEvery)
    }
    socket.onmessage = (event: MessageEvent<string | ArrayBuffer>) => {
      this.heard = Date.now()
      if (typeof event.data === 'string') this.receive(event.data)
      else this.receiveBinary(new Uint8Array(event.data))
    }
    socket.onclose = (event) => {
      if (this.socket !== socket) return
      this.socket = undefined
      clearInterval(this.pinger)
      if (opened) {
        this.broke = performance.now()
        counted('break')
      }
      this.setStatus('offline')
      for (const [id, c] of this.calls) {
        this.calls.delete(id)
        c.reject(new ServiceError(0, 'the connection to the server was lost'))
      }
      // A refused upgrade (401) closes before opening, as does a server
      // that is down. An authenticated request tells them apart: a 401
      // refreshes the session as for any request, while a server that is
      // down fails it and leaves the session alone
      const retry = () => {
        const delay = Math.min(500 * 2 ** this.attempts++, 15_000)
        logger.Tags('socket').With('code', event.code).debug('disconnected, retrying in %dms', delay)
        this.retry = setTimeout(() => this.connect(), delay)
      }
      if (!opened && this.attempts > 0) void http.get(this.endpoint.probe, { capture: false }).catch(() => undefined).finally(retry)
      else retry()
    }
  }

  private ping() {
    if (Date.now() - this.lastPong > pingEvery + pongWithin) {
      logger.Tags('socket').warn('no answer from the server; reconnecting')
      this.socket?.close()
      return
    }
    this.sendPing()
  }

  private sendPing() {
    const now = performance.now()
    if (this.send({ type: 'ping' })) this.pinged ??= now
  }

  // Resends what the server must know after a reconnect
  private resume() {
    for (const [sub, s] of this.subs) {
      this.send({ type: 'subscribe', sub, query: s.query, params: s.params, after: s.pos, tenant: s.tenant, trace: newTraceId() })
    }
    for (const [key, state] of this.presence) {
      const [tenant, object] = splitPresenceKey(key)
      this.send({ type: 'presence', object, state, tenant })
    }
    for (const c of this.commands.values()) this.send(c.frame)
    for (const l of this.openListeners) l()
  }

  private receive(text: string) {
    let frame: Frame
    try {
      frame = JSON.parse(text) as Frame
    } catch {
      return
    }
    recordFrame('in', frame.type, this.secretCalls.has(String(frame.id)) ? JSON.stringify({ type: frame.type, id: frame.id, data: '•••' }) : text)
    switch (frame.type) {
      case 'pong':
        this.lastPong = Date.now()
        if (this.pinged !== undefined) took('roundtrip', this.pinged)
        this.pinged = undefined
        return
      case 'hello':
        this.hello = { connection: String(frame.connection), userId: String(frame.userId), color: String(frame.color) }
        this.own.add(this.hello.connection)
        for (const l of this.statusListeners) l()
        return
      case 'ack': {
        const c = this.commands.get(String(frame.id))
        if (c) {
          this.commands.delete(String(frame.id))
          c.resolve(frame as unknown as Ack)
        }
        return
      }
      case 'rejected': {
        const c = this.commands.get(String(frame.id))
        if (c) {
          this.commands.delete(String(frame.id))
          c.reject(new CommandRejected(Number(frame.code), String(frame.message), frame.errorCode as string | undefined, (frame.problems as Problem[]) ?? []))
        }
        return
      }
      case 'snapshot':
      case 'change': {
        const s = this.subs.get(String(frame.sub))
        if (!s) return
        s.refused = false
        const pos = (frame.pos as Position) ?? {}
        for (const [k, v] of Object.entries(pos)) if (v > (s.pos[k] ?? 0)) s.pos[k] = v
        if (frame.type === 'snapshot') s.handlers.onSnapshot(frame.data, pos)
        else s.handlers.onChange(frame.delta as Delta, pos)
        return
      }
      case 'subError': {
        const s = this.subs.get(String(frame.sub))
        if (!s) return
        const err = new ServiceError(Number(frame.code), String(frame.message), frame.errorCode as string | undefined)
        if (mayComeLater(err)) {
          if (s.refused) return // asked again, and still not there
          s.refused = true
        } else this.subs.delete(String(frame.sub))
        logger.fromError(err).With('query', s.query).warn('subscription to %s failed', s.query)
        s.handlers.onError?.(err)
        return
      }
      case 'event': {
        this.calls.get(String(frame.id))?.onEvent(String(frame.event), frame.data)
        return
      }
      case 'end': {
        const c = this.calls.get(String(frame.id))
        if (!c) return
        this.calls.delete(String(frame.id))
        this.secretCalls.delete(String(frame.id))
        const code = Number(frame.code)
        if (code >= 300) c.reject(new ServiceError(code, String(frame.message ?? ''), frame.errorCode as string | undefined))
        else c.resolve()
        return
      }
    }
    const listeners = this.frameListeners.get(frame.type)
    if (listeners) for (const l of listeners) l(frame)
  }

  private receiveBinary(msg: Uint8Array) {
    if (msg.length < 4) return
    recordFrame('in', 'binary', msg)
    const channel = new DataView(msg.buffer, msg.byteOffset).getUint32(0)
    this.channels.get(channel)?.(msg.subarray(4))
  }
}

// Whether a query refused now may open once an app or the person's access
// changes
function mayComeLater(err: ServiceError): boolean {
  return err.errorCode === 'unknown_query' || err.status === 403
}

// The window's live connection
export const live = new LiveConnection()

// A presence's key: the tenant (none for the connection's own) and the object
function presenceKey(object: string, tenant?: string): string {
  return `${tenant ?? ''}|${object}`
}

function splitPresenceKey(key: string): [string | undefined, string] {
  const i = key.indexOf('|')
  return [key.slice(0, i) || undefined, key.slice(i + 1)]
}
