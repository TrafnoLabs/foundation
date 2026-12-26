// The comments sidebar (forge 35b-3): a docs page's comment threads beside
// its document, as the live query docs.comments gives them, each anchored
// to the range it is about (anchors.ts) or detached with its quote when
// that text is gone. Comments are records changed only by the docs app's
// commands (docs.comment.add, .update, .delete), so everyone sees them as
// they are made, resolved and assigned. Selecting text and pressing the
// toolbar's comment button starts a thread on it.

import { useEffect, useMemo, useRef, useState } from 'react'
import type { Editor } from '@tiptap/react'
import { Box, Button, Chip, IconButton, MenuItem, Select, Stack, TextField, Tooltip, Typography } from '@mui/material'
import CheckIcon from '@mui/icons-material/Check'
import ReplayIcon from '@mui/icons-material/Replay'
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutlineOutlined'
import CloseIcon from '@mui/icons-material/Close'
import { live } from '../../live/LiveConnection.ts'
import { useQuery } from '../../live/useQuery.ts'
import { newRecordId } from '../../services/Records.ts'
import { useSession } from '../../session/session.ts'
import type { CollabSession } from '../markdown/collab/CollabSession.ts'
import { fragmentOf } from './content.ts'
import { richTextSchema } from './extensions.ts'
import { decodeAnchor, encodeAnchor, findQuote } from './anchors.ts'
import { setCommentRanges, type CommentRange } from './commentHighlights.ts'

export interface Comment {
  _id: string
  thread: string
  author: string
  body: string
  mentions?: string[]
  assignee?: string
  resolved?: boolean
  anchor?: string
  quote?: string
  _createdAt?: string
}

export interface Person {
  id: string
  name: string
}

interface CommentsResult {
  access: string
  comments: Comment[]
}

// A thread waiting to be written: the range it is about
export interface PendingComment {
  anchor?: string
  quote: string
}

// pendingFrom makes a new thread's anchor from the editor's selection
export function pendingFrom(editor: Editor, session: CollabSession): PendingComment | undefined {
  const { from, to } = editor.state.selection
  if (to <= from) return undefined
  return { anchor: encodeAnchor(richTextSchema(), fragmentOf(session.doc), { from, to }), quote: editor.state.doc.textBetween(from, to, ' ').slice(0, 500) }
}

// @name in a comment's text: the people whose name follows an @
function mentionsIn(text: string, people: Person[]): string[] {
  const found = new Set<string>()
  for (const p of people) {
    const handle = p.name.replace(/\s+/g, '')
    if (handle && new RegExp(`@${handle.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\b`, 'i').test(text)) found.add(p.id)
  }
  return [...found]
}

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}

export function CommentsPanel({ editor, session, page, people = [], pending, quiet, onPendingDone, onAccess, active, onActive }: {
  editor: Editor
  session: CollabSession
  page: string
  people?: Person[]
  pending?: PendingComment
  // Takes no room beside the text while there is nothing in it (forge 81a-2)
  quiet?: boolean
  onPendingDone(): void
  onAccess?(access: string): void
  active?: string
  onActive(id?: string): void
}) {
  const { data } = useQuery<CommentsResult>('docs.comments', { page })
  const me = useSession().account?.user.id ?? ''
  const access = data?.access ?? ''
  const may = access === 'write' || access === 'comment'
  const [showResolved, setShowResolved] = useState(false)
  const [error, setError] = useState<string>()
  useEffect(() => onAccess?.(access), [access, onAccess])

  const comments = useMemo(() => data?.comments ?? [], [data])
  const threads = useMemo(() => comments.filter((c) => !c.thread), [comments])
  const replies = useMemo(() => {
    const by = new Map<string, Comment[]>()
    for (const c of comments) if (c.thread) by.set(c.thread, [...(by.get(c.thread) ?? []), c])
    return by
  }, [comments])

  // Where each open thread's anchor is now, found again as the text changes
  const [ranges, setRanges] = useState<Map<string, CommentRange>>(new Map())
  useEffect(() => {
    const fragment = fragmentOf(session.doc)
    const find = () => {
      const next = new Map<string, CommentRange>()
      for (const t of threads) {
        if (t.resolved) continue
        const r = (t.anchor && decodeAnchor(richTextSchema(), fragment, t.anchor)) || (t.quote && !editor.isDestroyed && findQuote(editor.state.doc, t.quote))
        if (r) next.set(t._id, { id: t._id, ...r })
      }
      setRanges(next)
    }
    find()
    let timer: ReturnType<typeof setTimeout> | undefined
    const changed = () => {
      clearTimeout(timer)
      timer = setTimeout(find, 250)
    }
    fragment.observeDeep(changed)
    return () => {
      clearTimeout(timer)
      fragment.unobserveDeep(changed)
    }
  }, [editor, session, threads])
  useEffect(() => {
    if (!editor.isDestroyed) editor.view.dispatch(setCommentRanges(editor.state.tr, [...ranges.values()], active))
  }, [editor, ranges, active])

  const run = (p: Promise<unknown>) => p.then(() => setError(undefined), (e: unknown) => setError(errorText(e)))
  const add = (body: string, extra: Record<string, unknown>) =>
    run(live.command('docs.comment.add', newRecordId(), { page, body, mentions: mentionsIn(body, people), ...extra }))
  const update = (id: string, args: Record<string, unknown>) => run(live.command('docs.comment.update', id, args))
  const remove = (id: string) => run(live.command('docs.comment.delete', id, {}))
  const select = (id: string) => {
    onActive(id)
    const r = ranges.get(id)
    if (r) editor.chain().setTextSelection(r).scrollIntoView().run()
  }

  const shown = threads.filter((t) => showResolved || !t.resolved)
  if (quiet && !pending && !error && threads.length === 0) return null
  const nameOf = (id?: string) => (id ? (id === me ? 'You' : people.find((p) => p.id === id)?.name ?? `User ${id}`) : '')
  return (
    <Box data-comments sx={{ width: 300, flexShrink: 0, borderLeft: 1, borderColor: 'divider', overflow: 'auto', p: 1, display: 'flex', flexDirection: 'column', gap: 1 }}>
      <Stack sx={{ alignItems: 'center' }} direction="row" spacing={1}>
        <Typography variant="subtitle2" sx={{ flex: 1 }}>Comments</Typography>
        <Button size="small" onClick={() => setShowResolved((s) => !s)}>{showResolved ? 'Hide resolved' : 'Show resolved'}</Button>
      </Stack>
      {error && <Typography variant="caption" color="error">{error}</Typography>}
      {pending && may && (
        <NewComment quote={pending.quote} people={people} onCancel={onPendingDone}
          onSend={(body, assignee) => {
            void add(body, { anchor: pending.anchor ?? '', quote: pending.quote, assignee: assignee || undefined })
            onPendingDone()
          }} />
      )}
      {!pending && may && threads.length === 0 && (
        <Typography variant="body2" color="text.secondary">Select text and press the comment button to start a thread.</Typography>
      )}
      {shown.map((t) => {
        const detached = !t.resolved && !!t.anchor && !ranges.has(t._id)
        return (
          <Box key={t._id} data-thread={t._id} onClick={() => select(t._id)}
            sx={{ border: 1, borderColor: t._id === active ? 'primary.main' : 'divider', borderRadius: 1, p: 1, cursor: 'pointer', opacity: t.resolved ? 0.6 : 1 }}>
            {t.quote && (
              <Typography variant="caption" color="text.secondary" component="div" sx={{ borderLeft: 2, borderColor: detached ? 'error.main' : 'warning.main', pl: 0.75, mb: 0.5, fontStyle: 'italic' }} noWrap>
                {t.quote}
              </Typography>
            )}
            {detached && <Chip size="small" label="Detached: the text is gone" sx={{ mb: 0.5 }} />}
            <CommentBody c={t} me={me} access={access} nameOf={nameOf} onEdit={(body) => update(t._id, { body, mentions: mentionsIn(body, people) })} onDelete={() => remove(t._id)} />
            {(replies.get(t._id) ?? []).map((r) => (
              <Box key={r._id} sx={{ mt: 1, pl: 1, borderLeft: 1, borderColor: 'divider' }}>
                <CommentBody c={r} me={me} access={access} nameOf={nameOf} onEdit={(body) => update(r._id, { body, mentions: mentionsIn(body, people) })} onDelete={() => remove(r._id)} />
              </Box>
            ))}
            <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center', mt: 0.5 }} onClick={(e) => e.stopPropagation()}>
              {may ? (
                <Select size="small" variant="standard" value={t.assignee ?? ''} displayEmpty disableUnderline sx={{ fontSize: 12, flex: 1 }}
                  inputProps={{ 'aria-label': 'Assign to' }}
                  onChange={(e) => void update(t._id, { assignee: String(e.target.value) })}>
                  <MenuItem value=""><em>Unassigned</em></MenuItem>
                  {me && <MenuItem value={me}>Me</MenuItem>}
                  {people.filter((p) => p.id !== me).map((p) => <MenuItem key={p.id} value={p.id}>{p.name}</MenuItem>)}
                  {t.assignee && t.assignee !== me && !people.some((p) => p.id === t.assignee) && <MenuItem value={t.assignee}>{nameOf(t.assignee)}</MenuItem>}
                </Select>
              ) : (
                <Typography variant="caption" sx={{ flex: 1 }}>{t.assignee ? `Assigned to ${nameOf(t.assignee)}` : ''}</Typography>
              )}
              {may && (
                <Tooltip title={t.resolved ? 'Reopen' : 'Resolve'}>
                  <IconButton size="small" aria-label={t.resolved ? 'Reopen' : 'Resolve'} onClick={() => void update(t._id, { resolved: !t.resolved })}>
                    {t.resolved ? <ReplayIcon fontSize="small" /> : <CheckIcon fontSize="small" />}
                  </IconButton>
                </Tooltip>
              )}
            </Stack>
            {may && !t.resolved && t._id === active && (
              <Reply onSend={(body) => void add(body, { thread: t._id })} />
            )}
          </Box>
        )
      })}
    </Box>
  )
}

function CommentBody({ c, me, access, nameOf, onEdit, onDelete }: {
  c: Comment; me: string; access: string; nameOf(id?: string): string; onEdit(body: string): void; onDelete(): void
}) {
  const [editing, setEditing] = useState<string>()
  const own = c.author === me
  return (
    <Box onClick={(e) => editing !== undefined && e.stopPropagation()}>
      <Stack sx={{ alignItems: 'center' }} direction="row" spacing={0.5}>
        <Typography variant="caption" sx={{ fontWeight: 600, flex: 1 }}>{nameOf(c.author)}</Typography>
        {own && editing === undefined && <Button size="small" sx={{ minWidth: 0, fontSize: 11 }} onClick={(e) => { e.stopPropagation(); setEditing(c.body) }}>Edit</Button>}
        {(own || access === 'write') && (
          <IconButton size="small" aria-label="Delete comment" onClick={(e) => { e.stopPropagation(); onDelete() }}><DeleteOutlineIcon sx={{ fontSize: 16 }} /></IconButton>
        )}
      </Stack>
      {editing === undefined ? (
        <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap' }}>{c.body}</Typography>
      ) : (
        <Stack spacing={0.5}>
          <TextField size="small" multiline autoFocus value={editing} onChange={(e) => setEditing(e.target.value)} slotProps={{ htmlInput: { 'aria-label': 'Edit comment' } }} />
          <Stack sx={{ justifyContent: 'flex-end' }} direction="row" spacing={0.5}>
            <Button size="small" onClick={() => setEditing(undefined)}>Cancel</Button>
            <Button size="small" variant="contained" disabled={!editing.trim()} onClick={() => { onEdit(editing); setEditing(undefined) }}>Save</Button>
          </Stack>
        </Stack>
      )}
    </Box>
  )
}

function NewComment({ quote, people, onSend, onCancel }: { quote: string; people: Person[]; onSend(body: string, assignee: string): void; onCancel(): void }) {
  const [body, setBody] = useState('')
  const [assignee, setAssignee] = useState('')
  const me = useSession().account?.user.id ?? ''
  const ref = useRef<HTMLTextAreaElement>(null)
  useEffect(() => ref.current?.focus(), [])
  return (
    <Box data-new-comment sx={{ border: 1, borderColor: 'primary.main', borderRadius: 1, p: 1 }}>
      <Stack sx={{ alignItems: 'flex-start' }} direction="row">
        <Typography variant="caption" color="text.secondary" sx={{ flex: 1, fontStyle: 'italic', borderLeft: 2, borderColor: 'warning.main', pl: 0.75 }} noWrap>{quote}</Typography>
        <IconButton size="small" aria-label="Cancel comment" onClick={onCancel}><CloseIcon sx={{ fontSize: 16 }} /></IconButton>
      </Stack>
      <TextField inputRef={ref} size="small" fullWidth multiline minRows={2} placeholder="Comment (@name mentions)" value={body} onChange={(e) => setBody(e.target.value)}
        slotProps={{ htmlInput: { 'aria-label': 'New comment' } }} sx={{ my: 0.5 }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && body.trim()) onSend(body, assignee)
        }} />
      <Stack sx={{ alignItems: 'center' }} direction="row" spacing={0.5}>
        <Select size="small" variant="standard" value={assignee} displayEmpty disableUnderline sx={{ fontSize: 12, flex: 1 }} inputProps={{ 'aria-label': 'Assign to' }}
          onChange={(e) => setAssignee(String(e.target.value))}>
          <MenuItem value=""><em>Unassigned</em></MenuItem>
          {me && <MenuItem value={me}>Me</MenuItem>}
          {people.filter((p) => p.id !== me).map((p) => <MenuItem key={p.id} value={p.id}>{p.name}</MenuItem>)}
        </Select>
        <Button size="small" variant="contained" disabled={!body.trim()} onClick={() => onSend(body, assignee)}>Comment</Button>
      </Stack>
    </Box>
  )
}

function Reply({ onSend }: { onSend(body: string): void }) {
  const [body, setBody] = useState('')
  return (
    <Stack direction="row" spacing={0.5} sx={{ mt: 1 }} onClick={(e) => e.stopPropagation()}>
      <TextField size="small" fullWidth placeholder="Reply" value={body} onChange={(e) => setBody(e.target.value)} slotProps={{ htmlInput: { 'aria-label': 'Reply' } }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && !e.shiftKey && body.trim()) {
            e.preventDefault()
            onSend(body)
            setBody('')
          }
        }} />
    </Stack>
  )
}
