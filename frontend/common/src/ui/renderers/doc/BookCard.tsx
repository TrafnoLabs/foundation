// A book in a message (forge 81n-1): its cover, how far its reader is, and
// Read. The pages are the server's own, light enough for an old phone, so a
// computer shows them in a frame over the page and a phone by themselves.

import { useEffect, useState } from 'react'
import { Box, Button, Dialog, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import DownloadIcon from '@mui/icons-material/Download'
import MenuBookIcon from '@mui/icons-material/MenuBook'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import { MessageFiles, type BookAbout } from '../../../services/MessageFiles.ts'
import type { FileRef } from '../../../services/Records.ts'
import { useCompact } from '../../compact.ts'

export function BookCard({ file, tenant, message }: { file: FileRef; tenant: string | undefined; message: string }) {
  const compact = useCompact()
  const [about, setAbout] = useState<BookAbout | undefined>()
  const [problem, setProblem] = useState('')
  const [open, setOpen] = useState(false)
  const url = MessageFiles.readUrl(tenant, message, file.id)

  useEffect(() => {
    // again when the book is closed: how far its reader is has moved
    if (open) return
    let gone = false
    MessageFiles.about(tenant, message, file.id).then(
      (a) => { if (!gone) setAbout(a) },
      () => { if (!gone) setProblem('This book cannot be opened here.') },
    )
    return () => { gone = true }
  }, [tenant, message, file.id, open])

  const title = about?.title ?? file.name
  const read = about?.started ? 'Go on reading' : 'Read'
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
          {about?.started && <Typography variant="caption" color="text.secondary">{about.percent}% read</Typography>}
          {problem && <Typography variant="caption" color="text.secondary">{problem}</Typography>}
          <Stack direction="row" spacing={0.5} sx={{ mt: 'auto', alignItems: 'center' }}>
            {!problem && (compact
              ? <Button variant="contained" size="small" component="a" href={url} target="_blank" rel="noopener" sx={{ minHeight: 44 }}>{read}</Button>
              : <Button variant="contained" size="small" onClick={() => setOpen(true)}>{read}</Button>)}
            <Tooltip title="Download the file">
              <IconButton size="small" component="a" href={MessageFiles.url(tenant, message, file.id)} download={file.name} aria-label={`Download ${file.name}`} sx={size}><DownloadIcon fontSize="small" /></IconButton>
            </Tooltip>
          </Stack>
        </Stack>
      </Stack>
      {open && (
        <Dialog open fullScreen onClose={() => setOpen(false)} aria-label={title}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', px: 2, py: 0.5, borderBottom: 1, borderColor: 'divider' }}>
            <Typography noWrap sx={{ flex: 1 }}>{title}</Typography>
            <Tooltip title="Open in a browser tab of its own">
              <IconButton component="a" href={url} target="_blank" rel="noopener" aria-label="Open in a browser tab of its own" onClick={() => setOpen(false)}><OpenInNewIcon /></IconButton>
            </Tooltip>
            <Tooltip title="Close the book">
              <IconButton aria-label="Close the book" onClick={() => setOpen(false)}><CloseIcon /></IconButton>
            </Tooltip>
          </Stack>
          <Box component="iframe" src={url} title={title} sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox" sx={{ flex: 1, border: 0, width: '100%' }} />
        </Dialog>
      )}
    </Paper>
  )
}
