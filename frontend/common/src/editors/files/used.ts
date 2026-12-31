// The files the person opened last (forge 89n): kept on their Default
// workspace (workspace.file), for all of their workspaces, and shown to
// nobody else.

import { live } from '../../live/index.ts'
import { log } from '../../logging/Logger.ts'
import { fileTypes } from '../../services/Volume.ts'
import { workspaces } from '../../workspace/workspaceStore.ts'
import { isPage, readUsed } from './files.ts'

const usedLog = log.In('workspace').Tags('files')

const full = (path: readonly string[], type: string) => path.join('/') + (fileTypes.find((t) => t.type === type)?.extension ?? '')

function tell(args: { path: string; was?: string; gone?: boolean }) {
  const home = workspaces.get().workspaces.find((w) => w.isDefault)
  if (!home || (!args.was && !args.gone && readUsed(home.files)[0] === args.path)) return
  live.command('workspace.file', home.id, args).catch((err) => usedLog.fromError(err).warn('cannot remember the file was opened'))
}

// The file at path (folders from the knowledge base root, then its name) was opened
export function fileUsed(path: readonly string[], type: string) {
  if (!isPage(path, type)) tell({ path: full(path, type) })
}

export function fileRenamed(path: readonly string[], type: string, name: string) {
  tell({ path: full([...path.slice(0, -1), name], type), was: full(path, type) })
}

export function fileGone(path: readonly string[], type: string) {
  tell({ path: full(path, type), gone: true })
}
