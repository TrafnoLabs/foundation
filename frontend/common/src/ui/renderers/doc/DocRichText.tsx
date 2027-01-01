// doc.richText (forge 35b-1): a record's richText field edited together.
// The field's collaboration room (Collab.openDoc, kind record) holds the
// document as a document file does, {format: 1, doc}; the room's writer
// saves it with record.setRichText a second after typing pauses. The view
// is the workbench's rich-text editor (editors/richtext). Given page (forge
// 35b-3) it edits a docs page's document instead (kind docsPage), with the
// page's comments beside it and suggesting mode, always on for a Commenter,
// and (35b-5) the ✨ AI actions, sent to the chat's ✍️ Writer mode.

import { useEffect, useRef, useState } from 'react'
import { Alert, Box, Typography } from '@mui/material'
import { EditorContent, useEditor } from '@tiptap/react'
import type { EditorView } from '@tiptap/pm/view'
import { Collab } from '../../../services/Collab.ts'
import { useCollabSession, useCollabState } from '../../../editors/markdown/collab/useCollabSession.ts'
import { richTextContent } from '../../../editors/richtext/content.ts'
import { contentSx } from '../../../editors/richtext/contentSx.ts'
import { baseExtensions } from '../../../editors/richtext/extensions.ts'
import { enteredLink, pressedLink } from '../../../editors/richtext/linkPress.ts'
import { followLink } from '../../../editors/richtext/followLink.ts'
import { RichTextView, type RichTextMode, type RichTextSelection } from '../../../editors/richtext/RichTextView.tsx'
import { defaultStyles } from '../../../editors/richtext/styles.ts'
import type { SlashItem } from '../../../editors/richtext/blockOps.ts'
import type { BlockCommand } from '../../../editors/richtext/BlockChrome.tsx'
import { openWorkbenchLink } from '../../../workbench/links.ts'
import { useUiHost } from '../../UiHostContext.ts'
import type { RendererProps } from '../../points.ts'
import type { Person } from '../../../editors/richtext/CommentsPanel.tsx'
import type { ChipChoice } from '../../../editors/richtext/chips.ts'
import { aiMessage, modeOf, type AiRequest } from '../../../editors/richtext/aiActions.ts'
import { askChat } from '../../../editors/chat/requests.ts'
import { revealPassage } from '../../../editors/richtext/reveal.ts'
import { useUserNames } from '../../../components/undo/UndoButtons.tsx'
import { shownOf, type Shown } from '../../../editors/richtext/find.ts'
import { keeperOf, type KeeperInfo } from '../../../editors/richtext/keepers.ts'

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

type Room = { fileId: string; readOnly: boolean; suggestOnly?: boolean } | { error: string }

// What a richText field's editor takes, from doc.richText's props or a
// record form's field
export interface RichTextFieldProps {
  entity: string
  id: string
  field: string
  // A docs page whose document to edit, with its comments (35b-3), in
  // place of a record's field
  page?: string
  // Another kind of document room, in place of a record's field (forge
  // 68r-1: a Nexus space's or channel's, {kind: nexusDoc, ref: {space}})
  room?: { kind: string; ref: Record<string, unknown> }
  people?: Person[]
  // Smart chips' records (35b-4), offered by typing @
  chips?: ChipChoice[]
  mode?: RichTextMode
  toolbar?: boolean
  bare?: boolean
  outline?: boolean
  quiet?: boolean
  placeholder?: string
  minHeight?: number
  maxHeight?: number
  disabled?: boolean
  keepPlace?: boolean
  onPick?(text: string): void
  // A place in the page to go to and mark (forge 81a-8)
  show?: Shown
  onShown?(found: boolean): void
  onFindMore?(text: string): void
  label?: string
  onSaved?(at: number): void
  onLink?(href: string, text: string): boolean | Promise<boolean>
  onSelection?(s: RichTextSelection): void
  items?: SlashItem[]
  onCommand?(c: BlockCommand): void
  // A docs page's ✨ AI actions (35b-5), sent to the chat
  onAsk?(r: AiRequest): void
  // A page keeper's chips on the sections it owns (forge 62m-2c)
  keeper?: KeeperInfo
}

export default function DocRichText(p: RendererProps) {
  const host = useUiHost()
  const emit = useRef(p.emit)
  emit.current = p.emit
  const handles = useRef(p.handles)
  handles.current = p.handles
  const mode = (['page', 'pageless', 'compact', 'blocks'].includes(str(p.props.mode)) ? str(p.props.mode) : 'pageless') as RichTextMode
  const minHeight = p.props.minHeight as number | undefined
  const maxHeight = p.props.maxHeight as number | undefined
  // A page's comments are assigned and its @ chips name people: without a
  // people prop they are the tenant's members, when the person may list them
  // (forge 35e: the Docs app's walk found only Me to assign to)
  const members = useUserNames()
  const people = Array.isArray(p.props.people)
    ? (p.props.people as Person[])
    : [...members].map(([id, name]) => ({ id, name })).sort((x, y) => x.name.localeCompare(y.name))
  const room = roomOf(p.props.room)
  if (!room && !str(p.props.page) && !str(p.props.entity) && !str(p.props.id) && p.props.value && typeof p.props.value === 'object') {
    // A reader's links open (forge 170j-7: a lesson's article): a
    // workbench: link in Axiom, an outside one in a new tab
    return <StaticRichText value={p.props.value as Record<string, unknown>} minHeight={minHeight} maxHeight={maxHeight}
      onLink={(href) => (href.startsWith('workbench:') && host.registry ? openWorkbenchLink(host.registry, href) : false)} />
  }
  return (
    <RichTextField entity={str(p.props.entity)} id={str(p.props.id)} field={str(p.props.field)} mode={mode}
      page={str(p.props.page) || undefined} room={room} people={people}
      chips={Array.isArray(p.props.chips) ? (p.props.chips as ChipChoice[]) : undefined}
      keeper={keeperOf(p.props.keeper)}
      toolbar={p.props.toolbar !== false} bare={!!p.props.bare} outline={!!p.props.outline} quiet={!!p.props.quiet} placeholder={str(p.props.placeholder) || undefined}
      minHeight={minHeight} maxHeight={maxHeight} disabled={!!p.props.disabled}
      keepPlace={!!p.props.keepPlace}
      // What was pressed is asked for again where it is to be written in (forge 81a-2)
      onPick={p.handles('pick') ? (text) => { revealPassage(str(p.props.page), text); emit.current('pick', { text }) } : undefined}
      show={shownOf(p.props.show)} onShown={(found) => handles.current('shown') && emit.current('shown', { found })}
      onFindMore={p.handles('findMore') ? (text) => emit.current('findMore', { text }) : undefined}
      onSaved={(at) => handles.current('saved') && emit.current('saved', { at })}
      onSelection={(s) => handles.current('selection') && emit.current('selection', { ...s })}
      items={Array.isArray(p.props.items) ? (p.props.items as SlashItem[]) : undefined}
      onCommand={(c) => emit.current('command', { ...c })}
      onAsk={str(p.props.page) && host.registry && p.props.ai !== false ? (r) => askChat(host.registry!, { text: aiMessage(r, str(p.props.page)), mode: modeOf(r.action) }) : undefined}
      onLink={async (href, text) => {
        if (href.startsWith('workbench:') && host.registry) return openWorkbenchLink(host.registry, href)
        if (!handles.current('linkClicked')) return false
        emit.current('linkClicked', { href, text })
        return true
      }} />
  )
}

export function RichTextField(p: RichTextFieldProps) {
  const { entity, id, field, page } = p
  const other = p.room ? JSON.stringify(p.room) : ''
  const { tenant, dry } = useUiHost()
  const [room, setRoom] = useState<Room>()
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (!other && !page && (!entity || !id || !field)) return
    let alive = true
    const open = other
      ? Collab.openDoc({ ...(JSON.parse(other) as { kind: string; ref: Record<string, unknown> }), ...(tenant ? { tenant } : {}) })
      : page ? Collab.openDoc({ kind: 'docsPage', ref: { page } }) : Collab.openDoc({ kind: 'record', ref: { entity, id, field } })
    open
      .then((r) => alive && setRoom(r.fileId ? { fileId: r.fileId, readOnly: !!r.readOnly, suggestOnly: !!r.suggestOnly } : { error: r.message ?? 'cannot open' }))
      .catch((e: Error) => alive && setRoom({ error: e.message }))
    return () => {
      alive = false
    }
  }, [entity, id, field, page, other, attempt, tenant])
  if (!other && !page && (!entity || !id || !field)) return <Typography variant="body2" color="text.secondary">Save the record to edit this together.</Typography>
  if (!room) return <Box sx={{ minHeight: p.minHeight ?? 160 }} />
  if ('error' in room) return <Alert severity="error" variant="outlined">{room.error}</Alert>
  return (
    <RoomEditor key={room.fileId} fileId={room.fileId} readOnly={(room.readOnly && !room.suggestOnly) || !!p.disabled || !!dry} suggestOnly={!!room.suggestOnly && !p.disabled && !dry} p={p}
      // A dropped room (the server restarted, or the room emptied) is opened again
      onClosed={() => setTimeout(() => setAttempt((a) => a + 1), 500)} />
  )
}

function RoomEditor({ fileId, readOnly, suggestOnly, p, onClosed }: { fileId: string; readOnly: boolean; suggestOnly: boolean; p: RichTextFieldProps; onClosed(): void }) {
  const session = useCollabSession(fileId, readOnly, richTextContent)
  const state = useCollabState(session)
  const closed = useRef(onClosed)
  closed.current = onClosed
  useEffect(() => {
    if (state.status === 'closed') closed.current()
  }, [state.status])
  const saved = useRef(p.onSaved)
  saved.current = p.onSaved
  useEffect(() => {
    if (state.lastSavedAt) saved.current?.(state.lastSavedAt)
  }, [state.lastSavedAt])
  // A quiet reader's page is its text alone (forge 81a-2)
  const alone = !!p.quiet && !!p.disabled
  return (
    <RichTextView session={session} quiet={p.quiet} keepPlace={p.keepPlace} show={p.show} onShown={p.onShown} onFindMore={p.onFindMore} onPick={p.onPick} readOnly={readOnly} mode={p.mode ?? 'compact'} toolbar={p.toolbar} bare={p.bare} outline={p.outline} placeholder={p.placeholder}
      minHeight={p.minHeight} maxHeight={p.maxHeight} label={p.label} page={p.page} onLink={p.onLink} onSelection={p.onSelection}
      items={p.items} onCommand={p.onCommand} suggestOnly={suggestOnly} comments={p.page && !alone ? { page: p.page, people: p.people } : undefined} onAsk={alone ? undefined : p.onAsk} chips={p.chips} keeper={p.keeper} />
  )
}

// A room named by kind and ref (forge 68r-1), or none
function roomOf(v: unknown): { kind: string; ref: Record<string, unknown> } | undefined {
  if (!v || typeof v !== 'object') return undefined
  const r = v as { kind?: unknown; ref?: unknown }
  return typeof r.kind === 'string' && r.kind !== '' && r.ref && typeof r.ref === 'object' ? { kind: r.kind, ref: r.ref as Record<string, unknown> } : undefined
}

// A document shown read-only, such as a committed version
function StaticRichText({ value, minHeight, maxHeight, onLink }: { value: Record<string, unknown>; minHeight?: number; maxHeight?: number; onLink?(href: string): boolean | Promise<boolean> }) {
  const follow = useRef(onLink)
  follow.current = onLink
  const press = (view: EditorView, href: string | undefined): boolean => {
    if (!href) return false
    void followLink(view, href, '', { onLink: follow.current })
    return true
  }
  const editor = useEditor({
    extensions: baseExtensions(), editable: false, content: value,
    editorProps: {
      // A link opens what it names: through onLink, else an outside page in a new tab
      handleClick: (view, _pos, event) => press(view, pressedLink(event.target)),
      handleDOMEvents: { click: (view, event) => press(view, enteredLink(event)) && (event.preventDefault(), true) },
    },
  }, [])
  const key = JSON.stringify(value)
  useEffect(() => {
    if (editor && !editor.isDestroyed) editor.commands.setContent(JSON.parse(key) as Record<string, unknown>, false)
  }, [editor, key])
  return (
    <Box sx={(theme) => {
      const content = contentSx(theme, defaultStyles)
      return { minHeight, maxHeight, overflow: 'auto', ...content, '& .ProseMirror a': { ...content['& .ProseMirror a'], cursor: 'pointer' } }
    }} data-doc-richtext-static>
      <EditorContent editor={editor} />
    </Box>
  )
}
