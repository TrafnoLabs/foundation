// This window's one phone line (forge 63c-3): the microphone and the
// carrier's connection of the call this window has. It is kept apart from
// the page that shows it, so a page drawn anew does not drop the sound.
// What it uses of the browser is given to it, so `node --test` runs its
// tests.

import type { CallState, Joined, Joining } from './points.ts'

export interface LineState {
  call?: string // the call it is for
  status: 'idle' | 'asking' | 'asked' | 'joining' | 'on' | 'lost'
  muted: boolean
  why?: string // why the sound is lost
}

export interface Told {
  take(): void // the microphone is there: take the call
  ready(): void // joined: ring the number
  refused(reason: string): void // this window cannot take part
}

interface Browser {
  microphone(): Promise<MediaStream>
  join(provider: string, how: Joining): Promise<Joined>
  // Asks before the window is closed while on is set
  guard(on: boolean): void
}

// How long a line no page shows is kept: a page drawn anew is back long before
const kept = 10_000 // ms

const idle: LineState = { status: 'idle', muted: false }

// Why there is no microphone, for the person to read
export function noMicrophone(err: unknown): string {
  const name = err instanceof Error || (typeof err === 'object' && err) ? String((err as { name?: unknown }).name ?? '') : ''
  if (name === 'NotAllowedError' || name === 'SecurityError') return 'This browser may not use the microphone. Allow it in the browser’s address bar, then call again.'
  if (name === 'NotFoundError' || name === 'OverconstrainedError') return 'There is no microphone on this device. Connect one, then call again.'
  if (name === 'NotReadableError') return 'Another program is using the microphone. Close it, then call again.'
  return 'The microphone could not be used. Check it, then call again.'
}

export class Line {
  private state: LineState = idle
  private stream?: MediaStream
  private joined?: Joined
  private heard: CallState = ''
  private going?: ReturnType<typeof setTimeout>
  private swaps = 0 // the microphones chosen during this call
  private swapLater = false
  private readonly listeners = new Set<() => void>()
  private readonly browser: Browser

  constructor(browser: Browser) {
    this.browser = browser
  }

  getState = () => this.state

  subscribe = (l: () => void) => {
    this.listeners.add(l)
    return () => {
      this.listeners.delete(l)
    }
  }

  private set(s: Partial<LineState>) {
    this.state = { ...this.state, ...s }
    for (const l of this.listeners) l()
  }

  // Asks for the microphone for a call, once a call
  async ask(call: string, tell: Told) {
    if (this.state.call === call) return
    this.leave()
    this.set({ call, status: 'asking', muted: false, why: undefined })
    try {
      const stream = await this.browser.microphone()
      if (this.state.call !== call) return stop(stream) // the call went meanwhile
      this.stream = stream
      this.set({ status: 'asked' })
      tell.take()
    } catch (err) {
      if (this.state.call !== call) return
      this.set({ status: 'lost', why: noMicrophone(err) })
      tell.refused(noMicrophone(err))
    }
  }

  // Joins the call at the carrier with the token this window was given
  async join(call: string, provider: string, client: string, token: string, tell: Told) {
    if (this.state.call !== call || this.state.status !== 'asked' || !this.stream) return
    this.set({ status: 'joining' })
    try {
      const joined = await this.browser.join(provider, {
        client,
        token,
        microphone: this.stream,
        lost: (reason) => {
          if (this.state.call === call) this.set({ status: 'lost', why: reason })
        },
      })
      if (this.state.call !== call) return joined.leave()
      this.joined = joined
      joined.mute(this.state.muted)
      this.set({ status: 'on' })
      this.browser.guard(true)
      joined.heard?.(this.heard)
      tell.ready()
      if (this.swapLater) void this.changeMicrophone()
    } catch {
      if (this.state.call !== call) return
      const why = 'This browser could not reach the phone carrier. Check your connection, then call again.'
      this.drop()
      this.set({ status: 'lost', why })
      tell.refused(why)
    }
  }

  // Where the call stands; its end lets go of the microphone
  hear(call: string, state: CallState) {
    if (this.state.call !== call) return
    if (state === 'ended') return this.leave()
    if (state === this.heard) return
    this.heard = state
    this.joined?.heard?.(state)
  }

  // The page that shows the line is there, until the function it gives is
  // called. Its going is most often the call's end, so nothing rings on, and
  // soon the microphone is let go of. Another page may come in its place,
  // and then the two go on talking.
  shown(): () => void {
    clearTimeout(this.going)
    return () => {
      clearTimeout(this.going)
      if (this.state.status === 'idle') return
      this.joined?.heard?.('ended')
      this.heard = '' // told again where the call stands
      this.going = setTimeout(() => this.leave(), kept)
    }
  }

  mute(on: boolean) {
    if (this.state.status === 'idle') return
    this.joined?.mute(on)
    this.set({ muted: on })
  }

  // Another microphone was chosen: a call that goes on is heard through it
  // at once. One that cannot be used leaves the call as it was.
  async changeMicrophone() {
    const { call, status } = this.state
    if (!this.stream || status === 'lost') return
    if (status === 'joining') {
      this.swapLater = true // the carrier is taking the one it was given
      return
    }
    this.swapLater = false
    const swap = ++this.swaps
    const current = () => this.state.call === call && this.swaps === swap && this.state.status === status
    let stream: MediaStream | undefined
    try {
      stream = await this.browser.microphone()
      if (!current()) {
        stop(stream)
        // It joined meanwhile with the one before
        if (this.state.call === call && this.swaps === swap) void this.changeMicrophone()
        return
      }
      await this.joined?.microphone?.(stream)
      if (!current()) return stop(stream)
      const old = this.stream
      this.stream = stream
      this.joined?.mute(this.state.muted)
      if (old) stop(old)
    } catch {
      if (stream) stop(stream)
    }
  }

  changeSpeaker(id: string | undefined) {
    this.joined?.speaker?.(id)
  }

  private drop() {
    this.joined?.leave()
    this.joined = undefined
    if (this.stream) stop(this.stream)
    this.stream = undefined
    this.heard = ''
    this.swaps++
    this.swapLater = false
    this.browser.guard(false)
  }

  leave() {
    if (this.state.status === 'idle') return
    this.drop()
    this.state = idle
    this.set({})
  }
}

function stop(stream: MediaStream) {
  for (const t of stream.getTracks()) t.stop()
}

// Minutes and seconds, 4:07, or hours too, 1:04:07
export function clock(from: string | undefined, now: number): string {
  const start = from ? Date.parse(from) : NaN
  if (Number.isNaN(start)) return ''
  const s = Math.max(0, Math.floor((now - start) / 1000))
  const two = (n: number) => String(n).padStart(2, '0')
  const h = Math.floor(s / 3600)
  return h > 0 ? `${h}:${two(Math.floor((s % 3600) / 60))}:${two(s % 60)}` : `${Math.floor(s / 60)}:${two(s % 60)}`
}
