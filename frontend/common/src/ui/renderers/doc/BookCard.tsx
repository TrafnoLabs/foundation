// A book in a message: an EPUB file (forge 81n-1), or a book or some of its
// chapters its author shares (forge 81n-2, chat.book). Its cover, how far its
// reader is, and Read. The pages are the server's own, light enough for an old phone, so a
// computer shows them in a frame over the page and a phone by themselves.

import { useEffect, useState } from 'react'
import { Box, Button, Dialog, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material'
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
}

function BookView({ path, name, lines = [], at, download, version }: BookProps) {
  const compact = useCompact()
  const [about, setAbout] = useState<BookAbout | undefined>()
  const [problem, setProblem] = useState('')
  const [open, setOpen] = useState(false)
  const url = MessageFiles.pageUrl(path)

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
          {about?.cover
            ? <Box component="img" src={`${url}/cover`} alt="" sx={{ width: '100%', height: '100%', objectFit: 'contain' }} />
            : <MenuBookIcon color="disabled" fontSize="large" />}
        </Box>
        <Stack sx={{ minWidth: 0, flex: 1 }}>
          <Typography variant="subtitle2" noWrap title={title}>{title}</Typography>
          {about?.author && <Typography variant="body2" color="text.secondary" noWrap>{about.author}</Typography>}
          {lines.map((l) => <Typography key={l} variant="caption" color="text.secondary">{l}</Typography>)}
          {about?.started && <Typography variant="caption" color="text.secondary">{about.percent}% read</Typography>}
          {problem && <Typography variant="caption" color="text.secondary">{problem}</Typography>}
          <Stack direction="row" spacing={0.5} sx={{ mt: 'auto', alignItems: 'center' }}>
            {!problem && (compact
              ? <Button variant="contained" size="small" component="a" href={start} target="_blank" rel="noopener" sx={{ minHeight: 44 }}>{read}</Button>
              : <Button variant="contained" size="small" onClick={() => setOpen(true)}>{read}</Button>)}
            {download && (
              <Tooltip title="Download the file">
                <IconButton size="small" component="a" href={download.url} download={download.name} aria-label={`Download ${download.name}`} sx={size}><DownloadIcon fontSize="small" /></IconButton>
              </Tooltip>
            )}
          </Stack>
        </Stack>
      </Stack>
      {open && <BookFrame url={start} title={title} onClose={() => setOpen(false)} />}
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
export function SharedBook({ node }: RendererProps) {
  const tenant = useLiveTenant()
  const p = (node.props ?? {}) as { book?: string; title?: string; label?: string; news?: string; part?: number; download?: boolean; ended?: boolean; version?: number; source?: string; text?: string }
  const quoted = bookPassage(p.source ?? '')
  if (quoted) return <Passage url={MessageFiles.pageUrl(MessageFiles.sharedPath(tenant, quoted.book)) + passageQuery(quoted, p.text ?? '')} title={p.title ?? ''} />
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
      download={p.download ? { url: `${MessageFiles.pageUrl(path)}/file`, name: title } : undefined} />
  )
}

function Passage({ url, title }: { url: string; title: string }) {
  const compact = useCompact()
  const [open, setOpen] = useState(false)
  if (compact) return <Button size="small" component="a" href={url} target="_blank" rel="noopener" startIcon={<MenuBookIcon />} sx={{ minHeight: 44 }}>Read it there</Button>
  return (
    <>
      <Button size="small" startIcon={<MenuBookIcon />} onClick={() => setOpen(true)}>Read it there</Button>
      {open && <BookFrame url={url} title={title} onClose={() => setOpen(false)} />}
    </>
  )
}
