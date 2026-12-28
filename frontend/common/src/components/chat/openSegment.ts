// Opening a cited passage (forge 15b): a Chronicle entry in its editor, a
// Volume file at the cited lines, a PDF with the passage marked (forge 84c-1), or (forge 18f) whatever its workbench:
// link opens, such as a Blackboards section on its board, or (forge 63l-1) a
// web page in a new browser tab. Chat's citations and the chat.sources
// primitive (an agent run's or a draft's sources) share it.

import { ChronicleObject } from '../../editors/chronicle/ChronicleObject.ts'
import { openMarkdownAt } from '../../editors/markdown/openMarkdown.ts'
import { log } from '../../logging/index.ts'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { openWorkbenchLink } from '../../workbench/links.ts'

export interface OpenableSegment {
  title: string
  snippet?: string // how the passage begins
  location: { entryId?: string; path?: string; startLine?: number; endLine?: number; page?: number; link?: string }
}

// Whether a segment names something to open
export function openable(segment: OpenableSegment): boolean {
  return !!(segment.location.entryId || segment.location.path || segment.location.link)
}

// Opens what a segment cites; false when it names nothing. claim is what the
// reply cited it for, when a citation in it was pressed.
export function openSegment(registry: EditorRegistry, segment: OpenableSegment, claim?: string): boolean {
  const { entryId, path, startLine, endLine, page, link } = segment.location
  if (link && /^https?:\/\//i.test(link)) {
    // a web page read by web.read (forge 63l-1) opens in a new browser tab
    window.open(link, '_blank', 'noopener,noreferrer')
    return true
  }
  if (link) {
    openWorkbenchLink(registry, link).catch((err: unknown) => log.In('chat').fromError(err).With('link', link).warn('cannot open the cited place'))
    return true
  }
  if (entryId) {
    registry.edit(new ChronicleObject({ id: entryId, title: segment.title }))
    return true
  }
  if (!path) return false
  openMarkdownAt(registry, path, startLine ? [startLine, endLine ?? startLine] : undefined, { page, starts: segment.snippet, claim }).catch((err: unknown) =>
    log.In('chat').fromError(err).With('path', path).warn('cannot open the cited file'),
  )
  return true
}
