// A book in a message: an EPUB file (forge 81n-1), or a book or some of its
// chapters its author shares (forge 81n-2, chat.book). Its cover, how far its
// reader is, and Read. The pages are the server's own, light enough for an old phone, so a
// computer shows them in a frame over the page and a phone by themselves.

import { useEffect, useState } from 'react'
import { Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, IconButton, Link, Paper, Stack, Tooltip, Typography } from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import DownloadIcon from '@mui/icons-material/Download'
import MenuBookIcon from '@mui/icons-material/MenuBook'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import { MessageFiles, type BookAbout } from '../../../services/MessageFiles.ts'
import { bookPassage, passageQuery } from '../../../services/messageFilePath.ts'
import { useLiveTenant } from '../../../live/useQuery.ts'
import type { FileRef } from '../../../services/Records.ts'
import { useCompact } from '../../compact.ts'
import type { RendererProps } from '../../points.ts'

interface BookProps {
  path: string // where it is read, under the API
  name: string // its title until the book says it itself
  lines?: string[] // what is said of it beside its author
  at?: string // where Read begins, after its address; where its reader is when left out
  download?: { url: string; name: string }
  version?: string // another whenever the book changed
  adult?: boolean // marked as for adults: no cover, and a question before it opens
  onAuthor?: () => void // opens its author's page
  onTakeBack?: () => void // for its author
}

// Whether this browser's person said they are an adult who wants a book open,
// so that it is asked once for each
const adultKey = (path: string) => `axiom.book.adult.${path}`

function useAdult(path: string, marked: boolean): [ask: boolean, open: () => void] {
  const [opened, setOpened] = useState(() => {
    try { return localStorage.getItem(adultKey(path)) === 'yes' } catch { return false }
  })
  return [marked && !opened, () => {
    setOpened(true)
    try { localStorage.setItem(adultKey(path), 'yes') } catch { /* asked again next time */ }
  }]
}

// The question before a book for adults opens. On a phone, yes is itself the
// link to the book, which a browser would not let a script open.
function AdultQuestion({ title, href, onYes, onNo }: { title: string; href?: string; onYes(): void; onNo(): void }) {
  return (
    <Dialog open onClose={onNo} maxWidth="xs">
      <DialogTitle>This book is for adults</DialogTitle>
      <DialogContent>
        <DialogContentText>Its author marked {title ? `“${title}”` : 'it'} as for adults. Open it only if you are one.</DialogContentText>
      </DialogContent>
      <DialogActions>
        <Button onClick={onNo}>Not now</Button>
        {href
          ? <Button variant="contained" component="a" href={href} target="_blank" rel="noopener" onClick={onYes}>I am an adult, open it</Button>
          : <Button variant="contained" onClick={onYes}>I am an adult, open it</Button>}
      </DialogActions>
    </Dialog>
  )
}

function BookView({ path, name, lines = [], at, download, version, adult, onAuthor, onTakeBack }: BookProps) {
  const compact = useCompact()
  const [about, setAbout] = useState<BookAbout | undefined>()
  const [problem, setProblem] = useState('')
  const [open, setOpen] = useState(false)
  const url = MessageFiles.pageUrl(path)
  const [ask, allow] = useAdult(path, !!adult)
  const [asking, setAsking] = useState(false)
  const [taking, setTaking] = useState(false)

  useEffect(() => {
    // again when the book is closed: how far its reader is has moved
    if (open) return
    let gone = false
    MessageFiles.about(path).then(
      (a) => { if (gone) return; setAbout(a); setProblem('') },
      () => { if (!gone) setProblem('This book cannot be opened here.') },
    )
    return () => { gone = true }
  }, [path, version, open])

  const title = about?.title ?? name
  const start = at ? url + at : url
  const read = about?.started && !at ? 'Go on reading' : 'Read'
  const size = compact ? { width: 44, height: 44 } : undefined
  return (
    <Paper variant="outlined" sx={{ p: 1, width: 360, maxWidth: '100%' }}>
      <Stack direction="row" spacing={1.5}>
        <Box sx={{ width: 64, height: 96, flexShrink: 0, display: 'flex', alignItems: 'center', justifyContent: 'center', bgcolor: 'action.hover', borderRadius: 0.5, overflow: 'hidden' }}>
          {about?.cover && !ask
            ? <Box component="img" src={`${url}/cover`} alt="" sx={{ width: '100%', height: '100%', objectFit: 'contain' }} />
            : <MenuBookIcon color="disabled" fontSize="large" />}
        </Box>
        <Stack sx={{ minWidth: 0, flex: 1 }}>
          <Typography variant="subtitle2" noWrap title={title}>{title}</Typography>
          {about?.author && (onAuthor
            ? <Link component="button" type="button" variant="body2" onClick={onAuthor} noWrap sx={{ textAlign: 'left', ...(compact && { minHeight: 32 }) }}>{about.author}</Link>
            : <Typography variant="body2" color="text.secondary" noWrap>{about.author}</Typography>)}
          {adult && <Chip label="For adults" size="small" color="warning" variant="outlined" sx={{ alignSelf: 'flex-start', my: 0.25 }} />}
          {lines.map((l) => <Typography key={l} variant="caption" color="text.secondary">{l}</Typography>)}
          {about?.started && <Typography variant="caption" color="text.secondary">{about.percent}% read</Typography>}
          {problem && <Typography variant="caption" color="text.secondary">{problem}</Typography>}
          <Stack direction="row" spacing={0.5} sx={{ mt: 'auto', alignItems: 'center' }}>
            {!problem && (ask
              ? <Button variant="contained" size="small" onClick={() => setAsking(true)} sx={compact ? { minHeight: 44 } : undefined}>{read}</Button>
              : compact
              ? <Button variant="contained" size="small" component="a" href={start} target="_blank" rel="noopener" sx={{ minHeight: 44 }}>{read}</Button>
              : <Button variant="contained" size="small" onClick={() => setOpen(true)}>{read}</Button>)}
            {download && !ask && (
              <Tooltip title="Download the file">
                <IconButton size="small" component="a" href={download.url} download={download.name} aria-label={`Download ${download.name}`} sx={size}><DownloadIcon fontSize="small" /></IconButton>
              </Tooltip>
            )}
            {onTakeBack && <Button size="small" color="inherit" onClick={() => setTaking(true)} sx={compact ? { minHeight: 44 } : undefined}>Take it back</Button>}
          </Stack>
        </Stack>
      </Stack>
      {open && <BookFrame url={start} title={title} onClose={() => setOpen(false)} />}
      {asking && <AdultQuestion title={title} href={compact ? start : undefined} onNo={() => setAsking(false)} onYes={() => { allow(); setAsking(false); if (!compact) setOpen(true) }} />}
      {taking && (
        <Dialog open onClose={() => setTaking(false)} maxWidth="xs">
          <DialogTitle>Take it back?</DialogTitle>
          <DialogContent>
            <DialogContentText>The copy here is deleted for good, and nobody can read it any more. What people wrote about it stays.</DialogContentText>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setTaking(false)}>Leave it</Button>
            <Button variant="contained" color="error" onClick={() => { setTaking(false); onTakeBack?.() }}>Take it back</Button>
          </DialogActions>
        </Dialog>
      )}
    </Paper>
  )
}

function BookFrame({ url, title, onClose }: { url: string; title: string; onClose(): void }) {
  return (
    <Dialog open fullScreen onClose={onClose} aria-label={title}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', px: 2, py: 0.5, borderBottom: 1, borderColor: 'divider' }}>
        <Typography noWrap sx={{ flex: 1 }}>{title}</Typography>
        <Tooltip title="Open in a browser tab of its own">
          <IconButton component="a" href={url} target="_blank" rel="noopener" aria-label="Open in a browser tab of its own" onClick={onClose}><OpenInNewIcon /></IconButton>
        </Tooltip>
        <Tooltip title="Close the book">
          <IconButton aria-label="Close the book" onClick={onClose}><CloseIcon /></IconButton>
        </Tooltip>
      </Stack>
      <Box component="iframe" src={url} title={title} sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox" sx={{ flex: 1, border: 0, width: '100%' }} />
    </Dialog>
  )
}

// An EPUB file of a message.
export function BookCard({ file, tenant, message }: { file: FileRef; tenant: string | undefined; message: string }) {
  return <BookView path={MessageFiles.readPath(tenant, message, file.id)} name={file.name} download={{ url: MessageFiles.url(tenant, message, file.id), name: file.name }} />
}

// chat.book: a book its author shares in a channel, or, given the source of a
// passage quoted from one, the button that opens the book there.
export function SharedBook({ node, emit, handles }: RendererProps) {
  const tenant = useLiveTenant()
  const p = (node.props ?? {}) as { book?: string; title?: string; label?: string; news?: string; part?: number; download?: boolean; adult?: boolean; mine?: boolean; ended?: boolean; version?: number; source?: string; text?: string }
  const quoted = bookPassage(p.source ?? '')
  if (quoted) return <Passage path={MessageFiles.sharedPath(tenant, quoted.book)} query={passageQuery(quoted, p.text ?? '')} title={p.title ?? ''} />
  if (!p.book) return null
  const title = p.title ?? ''
  if (p.ended) {
    return (
      <Paper variant="outlined" sx={{ p: 1.5, width: 360, maxWidth: '100%' }}>
        <Typography variant="subtitle2" noWrap title={title}>{title}</Typography>
        <Typography variant="body2" color="text.secondary">Its author has taken this book back.</Typography>
      </Paper>
    )
  }
  const path = MessageFiles.sharedPath(tenant, p.book)
  return (
    <BookView path={path} name={title} version={String(p.version ?? '')} lines={[p.label ?? '', p.news ? `New: ${p.news}` : ''].filter(Boolean)} at={p.news ? `/at?part=${p.part ?? 0}` : undefined}
      adult={p.adult} onAuthor={handles('author') ? () => emit('author') : undefined} onTakeBack={p.mine && handles('takeBack') ? () => emit('takeBack') : undefined}
      download={p.download ? { url: `${MessageFiles.pageUrl(path)}/file`, name: title } : undefined} />
  )
}

function Passage({ path, query, title }: { path: string; query: string; title: string }) {
  const compact = useCompact()
  const [open, setOpen] = useState(false)
  const [marked, setMarked] = useState(false)
  const [ask, allow] = useAdult(path, marked)
  const [asking, setAsking] = useState(false)
  const url = MessageFiles.pageUrl(path) + query
  useEffect(() => {
    let gone = false
    MessageFiles.about(path).then((a) => { if (!gone) setMarked(!!a.adult) }, () => { /* the page says why */ })
    return () => { gone = true }
  }, [path])
  return (
    <>
      {compact && !ask
        ? <Button size="small" component="a" href={url} target="_blank" rel="noopener" startIcon={<MenuBookIcon />} sx={{ minHeight: 44 }}>Read it there</Button>
        : <Button size="small" startIcon={<MenuBookIcon />} onClick={() => (ask ? setAsking(true) : setOpen(true))} sx={compact ? { minHeight: 44 } : undefined}>Read it there</Button>}
      {asking && <AdultQuestion title="" href={compact ? url : undefined} onNo={() => setAsking(false)} onYes={() => { allow(); setAsking(false); if (!compact) setOpen(true) }} />}
      {open && <BookFrame url={url} title={title} onClose={() => setOpen(false)} />}
    </>
  )
}
