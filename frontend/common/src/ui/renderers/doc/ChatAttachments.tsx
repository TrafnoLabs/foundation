// chat.attachments (forge 68v-2): a message's files. Pictures are
// thumbnails in a box of fixed height, so a list does not jump while they
// load, and open full size over the page; a book is a card that opens it to
// read (forge 81n-1); other files are chips that open or download.

import { useEffect, useState } from 'react'
import { Box, ButtonBase, Chip, Dialog, IconButton, Stack, Tooltip, Typography } from '@mui/material'
import BrokenImageIcon from '@mui/icons-material/BrokenImage'
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft'
import ChevronRightIcon from '@mui/icons-material/ChevronRight'
import CloseIcon from '@mui/icons-material/Close'
import DescriptionIcon from '@mui/icons-material/Description'
import DownloadIcon from '@mui/icons-material/Download'
import { useLiveTenant } from '../../../live/useQuery.ts'
import { MessageFiles } from '../../../services/MessageFiles.ts'
import type { FileRef } from '../../../services/Records.ts'
import type { RendererProps } from '../../points.ts'
import { useCompact } from '../../compact.ts'
import { BookCard } from './BookCard.tsx'
import { isBook, isPicture, sizeText } from './attachments.ts'

const HEIGHT = 160

function filesOf(v: unknown): FileRef[] {
  return Array.isArray(v) ? (v as FileRef[]).filter((f) => f && typeof f === 'object' && typeof f.name === 'string') : []
}

function Thumbnail({ file, src, open }: { file: FileRef; src: string; open: () => void }) {
  const [broken, setBroken] = useState(false)
  return (
    <ButtonBase onClick={open} aria-label={`Open ${file.name}`} title={file.name}
      sx={{ height: HEIGHT, minWidth: 80, maxWidth: '100%', borderRadius: 1, overflow: 'hidden', border: 1, borderColor: 'divider', bgcolor: 'action.hover' }}>
      {broken
        ? <BrokenImageIcon color="disabled" />
        : <Box component="img" src={src} alt={file.name} loading="lazy" onError={() => setBroken(true)} sx={{ height: HEIGHT, maxWidth: 320, width: 'auto', objectFit: 'cover', display: 'block' }} />}
    </ButtonBase>
  )
}

export function ChatAttachments(p: RendererProps) {
  const tenant = useLiveTenant()
  const compact = useCompact()
  const [at, setAt] = useState<number | undefined>()
  const message = typeof p.props.message === 'string' ? p.props.message : ''
  const files = filesOf(p.props.files)
  const outside = filesOf(p.props.outside)
  const may = p.props.open !== false
  const pictures = may ? files.filter((f) => isPicture(f.contentType)) : []
  const others = may ? files.filter((f) => !isPicture(f.contentType) && !isBook(f.contentType)) : []
  const books = may ? files.filter((f) => isBook(f.contentType)) : []
  const closed = may ? [] : files
  const url = (f: FileRef) => MessageFiles.url(tenant, message, f.id)
  const shown = at === undefined ? undefined : pictures[at]
  const count = pictures.length

  useEffect(() => {
    if (at === undefined) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowRight') setAt((i) => ((i ?? 0) + 1) % count)
      if (e.key === 'ArrowLeft') setAt((i) => ((i ?? 0) + count - 1) % count)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [at, count])

  if (files.length + outside.length === 0) return null
  const target = compact ? { width: 44, height: 44 } : undefined
  return (
    <Stack spacing={0.5} sx={{ my: 0.5 }}>
      {count > 0 && (
        <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1 }}>
          {pictures.map((f, i) => <Thumbnail key={f.id} file={f} src={url(f)} open={() => setAt(i)} />)}
        </Stack>
      )}
      {books.map((f) => <BookCard key={f.id} file={f} tenant={tenant} message={message} />)}
      {others.length + closed.length + outside.length > 0 && (
        <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1 }}>
          {others.map((f) => (
            <Chip key={f.id} component="a" clickable href={url(f)} target="_blank" rel="noopener" variant="outlined" icon={<DescriptionIcon />}
              label={`${f.name} · ${sizeText(f.size)}`} sx={compact ? { height: 44 } : undefined} />
          ))}
          {closed.map((f) => (
            <Tooltip key={f.id} title="Your role in this space does not let you open files">
              <span><Chip variant="outlined" disabled icon={<DescriptionIcon />} label={`${f.name} · ${sizeText(f.size)}`} /></span>
            </Tooltip>
          ))}
          {outside.map((f, i) => (
            <Tooltip key={i} title="Kept in the chat service it was posted in">
              <Chip variant="outlined" icon={<DescriptionIcon />} label={f.name} />
            </Tooltip>
          ))}
        </Stack>
      )}
      {shown && (
        <Dialog open fullScreen onClose={() => setAt(undefined)} aria-label={shown.name}
          slotProps={{ paper: { sx: { bgcolor: 'rgba(0, 0, 0, 0.92)', backgroundImage: 'none', color: 'common.white' } } }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', p: 1 }}>
            <Typography noWrap sx={{ flex: 1 }}>{shown.name}{count > 1 ? ` (${at! + 1} of ${count})` : ''}</Typography>
            <Tooltip title="Download">
              <IconButton component="a" href={url(shown)} download={shown.name} color="inherit" aria-label="Download" sx={target}><DownloadIcon /></IconButton>
            </Tooltip>
            <Tooltip title="Close">
              <IconButton color="inherit" aria-label="Close" onClick={() => setAt(undefined)} sx={target}><CloseIcon /></IconButton>
            </Tooltip>
          </Stack>
          <Box onClick={() => setAt(undefined)} sx={{ flex: 1, minHeight: 0, display: 'flex', alignItems: 'center', justifyContent: 'center', position: 'relative', p: 1 }}>
            <Box component="img" src={url(shown)} alt={shown.name} onClick={(e: React.MouseEvent) => e.stopPropagation()} sx={{ maxWidth: '100%', maxHeight: '100%', objectFit: 'contain' }} />
            {count > 1 && (
              <>
                <IconButton color="inherit" aria-label="Previous picture" onClick={(e) => { e.stopPropagation(); setAt((at! + count - 1) % count) }} sx={{ position: 'absolute', left: 8, bgcolor: 'rgba(0, 0, 0, 0.5)', ...target }}><ChevronLeftIcon /></IconButton>
                <IconButton color="inherit" aria-label="Next picture" onClick={(e) => { e.stopPropagation(); setAt((at! + 1) % count) }} sx={{ position: 'absolute', right: 8, bgcolor: 'rgba(0, 0, 0, 0.5)', ...target }}><ChevronRightIcon /></IconButton>
              </>
            )}
          </Box>
        </Dialog>
      )}
    </Stack>
  )
}

export default ChatAttachments
