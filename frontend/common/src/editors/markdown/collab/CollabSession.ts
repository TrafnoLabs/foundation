// One open markdown file: the shared Yjs document all three views bind to,
// its connection to the file's room, and the writer duties (seeding the
// document from the file and autosaving it) when the server elects us.

import { Awareness } from 'y-protocols/awareness'
import * as Y from 'yjs'
import { log } from '../../../logging/index.ts'
import { CollabProvider, type Control } from '../../../services/collab/CollabProvider.ts'
import { bridgeCursor, trackCursorSource } from './cursorBridge.ts'
import { placeEdits } from './edits.ts'
import { localUser, type LocalUser } from './localUser.ts'

export type CollabStatus = 'connecting' | 'syncing' | 'ready' | 'offline' | 'closed'

export interface Peer extends LocalUser {
  clientId: number
}

export interface CollabState {
  status: CollabStatus
  readOnly: boolean // the user may not write the Volume, so the views do not edit
  loaded: boolean // the document has been ready at least once, so views can show it
  writer: boolean
  saving: boolean
  // the writer has edits its autosave has not sent yet (forge 16b: a
  // workspace switch asks before closing such a tab)
  pending?: boolean
  lastSavedAt?: number
  saveError?: string
  closedReason?: string
  gone?: boolean // closed because the file was deleted (forge 89n)
  renamed?: string // the name the file was given while open
  peers: readonly Peer[]
  selection?: [number, number] // the local user's selected lines (from 1), when a range is selected
}

const saveDelayMs = 1000

const logger = log.In('collab').Tags('session')

type Listener = () => void

// What a room's shared document holds and how it becomes the file's text
// and back: a markdown file's Y.Text by default, a document file's
// Y.XmlFragment for the rich-text editor (forge 35b-1, editors/richtext)
export interface CollabContent {
  // Loads a fresh room from the file's text; false when it cannot, so the
  // room is never seeded (nor saved) with less than the file holds
  seed(text: string): boolean | void
  // The text the writer saves
  text(): string
  // Whether a tool's find and replace edits apply to it (kb.edit)
  edits?: boolean
  // Applies a tool's suggestions (forge 35b-5: docs.suggest), all or
  // none; why not when they cannot apply
  suggest?(control: Control): string | undefined
  // Puts in the cells a tool proposes (forge 80b-3), all or none; answers why
  // not
  propose?(cells: NonNullable<Control['cells']>): string | undefined
  // Puts an earlier document in place of the shared one as one change
  // (forge 35b-4: restoring a version); why not when it cannot
  restore?(doc: Record<string, unknown>): string | undefined
  // Whether views publish cursors y-codemirror and y-monaco both read
  bridgeCursors?: boolean
  // How long after the last change the writer saves, in milliseconds; a
  // second when left out (forge 80a-3: a large workbook waits longer)
  saveDelay?(): number
}

export type ContentFactory = (doc: Y.Doc) => CollabContent

export const markdownContent: ContentFactory = (doc) => {
  const ytext = doc.getText('markdown')
  return {
    seed: (text) => {
      if (text) ytext.insert(0, text)
    },
    text: () => ytext.toString(),
    edits: true,
    bridgeCursors: true,
  }
}

export class CollabSession {
  readonly fileId: string
  readonly doc = new Y.Doc()
  readonly ytext = this.doc.getText('markdown')
  readonly awareness = new Awareness(this.doc)
  private provider?: CollabProvider
  private readonly listeners = new Set<Listener>()
  private state: CollabState
  private synced = false
  private ready = false
  private lastSavedText?: string
  private sentText?: string // the save the server has not answered yet
  // A writer handed a room with unsaved changes saves them once it has the
  // room's document: saving before the sync would save what it lacks
  private saveWhenSynced = false
  // What the room asked of the writer before it had the whole document: an
  // answer made from part of it would lose the rest
  private askedEarly: Control[] = []
  private saveTimer?: ReturnType<typeof setTimeout>
  private untrackCursor?: () => void
  readonly content: CollabContent

  constructor(fileId: string, readOnly = false, content: ContentFactory = markdownContent) {
    this.fileId = fileId
    this.content = content(this.doc)
    this.state = { status: 'connecting', readOnly, loaded: false, writer: false, saving: false, peers: [] }
  }

  // Connects to the file's room; stop() disconnects, and the session can be started again
  start() {
    // setLocalState, not setLocalStateField: stop() cleared the state, and a field cannot be set on none
    this.awareness.setLocalState({ user: localUser() })
    this.awareness.on('change', this.onAwarenessChange)
    if (this.content.bridgeCursors) this.untrackCursor = trackCursorSource(this.awareness)
    this.doc.on('update', this.onDocUpdate)
    window.addEventListener('pagehide', this.flush)
    this.provider = new CollabProvider(this.fileId, this.doc, this.awareness, {
      onConnected: (connected) => {
        this.synced = false
        this.ready = false
        this.askedEarly = []
        this.update({ status: connected ? 'syncing' : 'offline' })
      },
      onSynced: () => {
        this.synced = true
        this.updateStatus()
        for (const control of this.askedEarly.splice(0)) this.onControl(control)
      },
      onControl: this.onControl,
      onClosed: (code, reason) => this.update({ status: 'closed', closedReason: reason, gone: code === 410 }),
      mapAwarenessState: this.content.bridgeCursors ? bridgeCursor : undefined,
    })
  }

  stop() {
    this.flush()
    window.removeEventListener('pagehide', this.flush)
    this.awareness.off('change', this.onAwarenessChange)
    this.untrackCursor?.()
    this.doc.off('update', this.onDocUpdate)
    this.provider?.destroy()
    this.provider = undefined
    this.update({ status: 'connecting', writer: false, saving: false, pending: false, peers: [] })
  }

  snapshot = (): CollabState => this.state

  subscribe = (listener: Listener) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  private readonly onControl = (control: Control) => {
    if (!this.synced && (control.op === 'compact' || control.op === 'edit')) {
      this.askedEarly.push(control)
      return
    }
    switch (control.op) {
      case 'role':
        this.update({ writer: !!control.writer })
        if (control.seed !== undefined) {
          // A fresh room: load the file, then let everyone else edit
          if (control.seed && this.content.seed(control.seed) === false) {
            this.update({ readOnly: true, saveError: 'This document holds something this editor cannot show yet, so it is not opened' })
            break
          }
          this.lastSavedText = this.content.text()
          this.provider?.sendControl({ op: 'seeded' })
          this.ready = true
        } else {
          this.ready = !!control.ready
        }
        if (control.writer && control.dirty) this.saveWhenSynced = true
        this.updateStatus()
        break
      case 'ready':
        this.ready = true
        this.updateStatus()
        break
      case 'saved':
        // What was sent is what the file holds: something typed since then is
        // still to be saved (forge 80a-3). Another's save is not known here.
        if (control.code === 200) this.lastSavedText = this.sentText
        this.sentText = undefined
        this.update({
          saving: false,
          lastSavedAt: control.code === 200 ? control.at : this.state.lastSavedAt,
          saveError: control.code === 200 ? undefined : control.message,
        })
        break
      case 'renamed':
        this.update({ renamed: control.name })
        break
      case 'compact':
        this.provider?.sendCompacted(Y.encodeStateAsUpdate(this.doc))
        break
      case 'edit':
        this.applyEdits(control)
        break
    }
  }

  // The writer applies a kb.edit tool call's edits to the shared text, so
  // every view and peer sees them, and answers whether they applied
  private applyEdits(control: Control) {
    if (!this.state.writer || !control.id) return
    if (control.restore) {
      const failed = this.content.restore ? this.content.restore(control.restore) : 'this document cannot be restored'
      this.provider?.sendControl({ op: 'edited', id: control.id, code: failed ? 409 : 200, message: failed })
      if (!failed) logger.With('fileId', this.fileId).info('restored an earlier version')
      return
    }
    if (control.suggestions) {
      const failed = this.content.suggest ? this.content.suggest(control) : 'this document does not take suggestions'
      this.provider?.sendControl({ op: 'edited', id: control.id, code: failed ? 409 : 200, message: failed })
      if (!failed) logger.With('fileId', this.fileId).info('applied %d suggestions from a tool', control.suggestions.length)
      return
    }
    if (control.cells) {
      const failed = this.content.propose ? this.content.propose(control.cells) : 'this document takes no proposed cells'
      this.provider?.sendControl({ op: 'edited', id: control.id, code: failed ? 409 : 200, message: failed })
      if (!failed) logger.With('fileId', this.fileId).info('put in cells a tool proposes')
      return
    }
    if (!this.content.edits) {
      this.provider?.sendControl({ op: 'edited', id: control.id, code: 409, message: 'this document is not edited by find and replace' })
      return
    }
    const placed = placeEdits(this.ytext.toString(), control.edits ?? [])
    if (typeof placed === 'string') {
      this.provider?.sendControl({ op: 'edited', id: control.id, code: 409, message: placed })
      return
    }
    this.doc.transact(() => {
      for (const e of placed) {
        this.ytext.delete(e.index, e.length)
        this.ytext.insert(e.index, e.replace)
      }
    }, 'tool')
    logger.With('fileId', this.fileId).info('applied %d edits from a tool', placed.length)
    this.provider?.sendControl({ op: 'edited', id: control.id, code: 200 })
  }

  private readonly onDocUpdate = () => {
    if (!this.state.writer || !this.ready) return
    clearTimeout(this.saveTimer)
    this.saveTimer = setTimeout(() => this.save(), this.content.saveDelay?.() ?? saveDelayMs)
    if (!this.state.pending) this.update({ pending: true })
  }

  // Saves now if a save is pending, e.g. when the page is closing
  private readonly flush = () => {
    if (this.saveTimer === undefined) return
    this.save()
  }

  private save() {
    clearTimeout(this.saveTimer)
    this.saveTimer = undefined
    const markdown = this.content.text()
    if (!this.state.writer || this.state.readOnly || markdown === this.lastSavedText) {
      if (this.state.pending) this.update({ pending: false })
      return // the room ignores a read-only save
    }
    logger.With('fileId', this.fileId).debug('saving %d characters', markdown.length)
    this.sentText = markdown
    this.provider?.sendControl({ op: 'save', markdown })
    this.update({ saving: true, pending: false })
  }

  private readonly onAwarenessChange = () => {
    const peers: Peer[] = []
    this.awareness.getStates().forEach((state, clientId) => {
      const user = state.user as LocalUser | undefined
      if (clientId !== this.doc.clientID && user) peers.push({ clientId, ...user })
    })
    this.update({ peers })
  }

  // Live Preview and Source report the local selection here, for the
  // workbench context; undefined when nothing is selected
  setSelection(lines?: [number, number]) {
    const now = this.state.selection
    if (now?.[0] === lines?.[0] && now?.[1] === lines?.[1]) return
    this.update({ selection: lines })
  }

  private updateStatus() {
    if (this.state.status === 'closed' || this.state.status === 'offline') return
    const ready = this.synced && this.ready
    if (ready && this.saveWhenSynced) {
      this.saveWhenSynced = false
      this.save()
    }
    this.update({ status: ready ? 'ready' : 'syncing', loaded: this.state.loaded || ready })
  }

  private update(patch: Partial<CollabState>) {
    this.state = { ...this.state, ...patch }
    for (const listener of this.listeners) listener()
  }
}
