// What windows.ts decides, kept free of the DOM and the live connection so
// that `node --test` runs its tests (forge 099-061).
import type { PresentUser } from '../live/usePresence.ts'

// checking: waiting for who else is there; asking: the person is asked;
// saving: saves and follows (alone, or Live follow); unsaved: Don't save
export type WindowMode = 'checking' | 'asking' | 'saving' | 'unsaved'

export type WindowChoice = 'follow' | 'unsaved'

export interface WindowsState {
  workspace?: string
  mode: WindowMode
  // how many other windows show this workspace
  others: number
  // the workspace was saved elsewhere while this window did not save
  changedElsewhere: boolean
}

export interface WindowsDeps {
  // the presence object of a workspace; undefined with nobody signed in
  object(ws: string): string | undefined
  // joins the object and gives every list of who is there until the
  // returned function leaves it
  join(object: string, seen: (list: PresentUser[]) => void, failed: (err: Error) => void): () => void
  // whether a connection is this window's, now or before a reload
  isMine(connection: string): boolean
  storedChoice(ws: string): WindowChoice | undefined
  storeChoice(ws: string, choice: WindowChoice | undefined): void
}

export class WorkspaceWindows {
  private state: WindowsState = { mode: 'checking', others: 0, changedElsewhere: false }
  private readonly listeners = new Set<() => void>()
  private leave?: () => void
  private readonly deps: WindowsDeps

  constructor(deps: WindowsDeps) {
    this.deps = deps
  }

  readonly get = () => this.state
  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  private set(next: Partial<WindowsState>) {
    this.state = { ...this.state, ...next }
    this.listeners.forEach((l) => l())
  }

  // This window now shows ws: it joins ws's presence and, from the first
  // list of who is there, saves (alone), keeps its choice, or asks
  enter(ws: string) {
    if (this.state.workspace === ws && this.leave) return
    this.leave?.()
    this.leave = undefined
    this.set({ workspace: ws, mode: 'checking', others: 0, changedElsewhere: false })
    const object = this.deps.object(ws)
    if (!object) {
      this.set({ mode: 'saving' })
      return
    }
    let left = false
    const stop = this.deps.join(
      object,
      (list) => {
        if (!left) this.seen(ws, list)
      },
      () => {
        if (!left && this.state.mode === 'checking') this.set({ mode: 'saving' })
      },
    )
    this.leave = () => {
      left = true
      stop()
    }
  }

  private seen(ws: string, list: PresentUser[]) {
    const others = list.filter((u) => !u.actor && !this.deps.isMine(u.connection)).length
    const { mode } = this.state
    if (mode !== 'checking' && mode !== 'asking') {
      this.set({ others })
    } else if (others === 0) {
      // Alone: a choice made beside another window lapses. While the person
      // is asked, the other window has gone, or was only the trace of one
      // that did not end cleanly: there is nothing left to choose
      this.deps.storeChoice(ws, undefined)
      this.set({ others, mode: 'saving' })
    } else {
      const choice = this.deps.storedChoice(ws)
      this.set({ others, mode: choice === 'follow' ? 'saving' : (choice ?? 'asking') })
    }
  }

  // The person's choice for this window: follow (save and take the
  // others' changes) or unsaved (neither)
  choose(choice: WindowChoice) {
    if (!this.state.workspace) return
    this.deps.storeChoice(this.state.workspace, choice)
    this.set({ mode: choice === 'follow' ? 'saving' : 'unsaved', changedElsewhere: false })
  }

  // The workspace was saved by another window while this one did not save
  noteChangedElsewhere() {
    if (this.state.mode === 'unsaved' && !this.state.changedElsewhere) this.set({ changedElsewhere: true })
  }
}
