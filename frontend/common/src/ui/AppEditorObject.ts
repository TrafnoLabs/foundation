import type { EditableObject } from '../workbench/points.ts'
import { newSessionId } from './UiSession.ts'

// An application page open as a top-level workbench tab, of the editor kind
// app:<appId>:<kind>; the tab id is app:<appId>:<kind>:<id>. The session id
// travels with the tab, in every window of its person that shows it; each
// window runs a session of its own under it (UiSession), which a reload
// resumes.
export class AppEditorObject implements EditableObject {
  readonly kind: string
  readonly id: string
  readonly name?: string
  readonly helpText?: string
  readonly params?: unknown
  readonly session: string
  // The tenant its page runs in when not the user's own (forge 68f-2: the
  // global tenant, for a Global spaces administrator)
  readonly tenant?: string

  constructor({ kind, id, name, helpText, params, session, tenant }: { kind: string; id: string; name?: string; helpText?: string; params?: unknown; session?: string; tenant?: string }) {
    this.kind = kind
    this.id = id
    this.name = name
    this.helpText = helpText
    this.params = params ?? { id }
    this.session = session ?? newSessionId()
    this.tenant = tenant
  }
}

// app:<appId>:<kind> → { app, kind }
export function parseKind(kind: string): { app: string; kind: string } {
  const [, app = '', k = ''] = kind.split(':')
  return { app, kind: k }
}
