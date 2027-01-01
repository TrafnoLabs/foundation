// The microphone and the speaker a person calls with (forge 099-174), kept
// by this browser, since another computer has others. What it uses of the
// browser is given to it, so `node --test` runs its tests.

export interface Device {
  id: string
  label: string
}

// What was chosen; left out is the computer's own
export interface Chosen {
  microphone?: Device
  speaker?: Device
}

export type Kind = keyof Chosen

export interface Listed {
  kind: string
  deviceId: string
  label: string
}

interface Store {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
}

const KEY = 'axiom.voice.devices'

function read(text: string | null): Chosen {
  try {
    const v = JSON.parse(text ?? '{}') as Record<string, unknown> | null
    const one = (d: unknown): Device | undefined => {
      const { id, label } = (d ?? {}) as Record<string, unknown>
      return typeof id === 'string' && id !== '' ? { id, label: typeof label === 'string' ? label : '' } : undefined
    }
    return { microphone: one(v?.microphone), speaker: one(v?.speaker) }
  } catch {
    return {}
  }
}

export class Devices {
  private chosen: Chosen
  private readonly listeners = new Set<() => void>()
  private readonly store: () => Store

  constructor(store: () => Store) {
    this.store = store
    this.chosen = this.kept()
  }

  private kept(): Chosen {
    try {
      return read(this.store().getItem(KEY))
    } catch {
      return {} // no storage here
    }
  }

  get = () => this.chosen

  subscribe = (l: () => void) => {
    this.listeners.add(l)
    return () => {
      this.listeners.delete(l)
    }
  }

  choose(kind: Kind, device: Device | undefined) {
    this.set({ ...this.chosen, [kind]: device })
    try {
      this.store().setItem(KEY, JSON.stringify(this.chosen))
    } catch {
      // private windows keep it only while they are open
    }
  }

  // Browsers give a device a new id now and then: the one chosen is known
  // by its name then, and kept under the id it has now
  learn(all: readonly Listed[]) {
    for (const kind of ['microphone', 'speaker'] as const) {
      const now = found(this.chosen[kind], listed(all, kind))
      if (now && now.id !== this.chosen[kind]?.id) this.choose(kind, now)
    }
  }

  // Another window of this browser chose
  heard(key: string | null) {
    if (key === KEY) this.set(this.kept())
  }

  private set(chosen: Chosen) {
    this.chosen = chosen
    for (const l of this.listeners) l()
  }
}

// The devices to choose from. "Default" and "Communications" are the
// browser's names for one of the others, which the computer's own stands for.
export function listed(all: readonly Listed[], kind: Kind): Device[] {
  const wanted = kind === 'microphone' ? 'audioinput' : 'audiooutput'
  return all.filter((d) => d.kind === wanted && d.label !== '' && !['', 'default', 'communications'].includes(d.deviceId)).map((d) => ({ id: d.deviceId, label: d.label }))
}

// The one chosen among those there are: by its id or, where the browser
// gave it a new one, by its name
export function found(chosen: Device | undefined, there: readonly Device[]): Device | undefined {
  if (!chosen) return undefined
  return there.find((d) => d.id === chosen.id) ?? there.find((d) => d.label === chosen.label)
}

interface Media {
  getUserMedia(c: MediaStreamConstraints): Promise<MediaStream>
  enumerateDevices(): Promise<Listed[]>
}

const clear = { echoCancellation: true, noiseSuppression: true, autoGainControl: true }

// Opens the microphone chosen, or the computer's own when that one is not
// connected: a call with another microphone is better than no call.
export async function openMicrophone(media: Media | undefined, chosen: Device | undefined): Promise<MediaStream> {
  // A page not served over HTTPS has no microphone at all
  if (!media) throw Object.assign(new Error('no media devices'), { name: 'NotAllowedError' })
  if (chosen) {
    try {
      return await media.getUserMedia({ audio: { ...clear, deviceId: { exact: chosen.id } } })
    } catch (err) {
      const name = String((err as { name?: unknown } | null)?.name ?? '')
      if (name !== 'OverconstrainedError' && name !== 'NotFoundError') throw err
    }
  }
  const own = await media.getUserMedia({ audio: clear })
  if (!chosen) return own
  // Now that the browser names them: it may be there under a new id
  const now = found(chosen, listed(await media.enumerateDevices().catch(() => []), 'microphone'))
  if (!now || now.id === chosen.id) return own
  try {
    const stream = await media.getUserMedia({ audio: { ...clear, deviceId: { exact: now.id } } })
    for (const t of own.getTracks()) t.stop()
    return stream
  } catch {
    return own
  }
}
