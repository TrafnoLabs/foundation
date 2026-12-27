// mui.fileView (forge 55h-1): a record's file shown in the page.

import { useEffect, useState } from 'react'
import { Box, Button, ButtonBase, Dialog, Skeleton, Stack, Typography } from '@mui/material'
import DownloadIcon from '@mui/icons-material/Download'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import { API_BASE, http } from '../../../../services/http/client.ts'
import { fileUrl, type FileRef } from '../../../../services/Records.ts'
import type { RendererProps } from '../../../points.ts'
import { TOUCH, useCompact } from '../../../compact.ts'
import { canOpen, viewOf } from './fileKinds.ts'

// An uploaded file is served sandboxed, in which a browser's own PDF reader
// does not run, so a PDF is read here and shown from memory, always as a PDF
// whatever it holds.
function useBody(url: string, as: 'pdf' | 'text' | undefined) {
  const [body, setBody] = useState<{ url: string; blob?: string; text?: string; failed?: boolean }>({ url: '' })
  useEffect(() => {
    if (!as || !url) return
    let gone = false
    let made = ''
    http.get<Blob>(url.slice(API_BASE.length), { responseType: 'blob', capture: false }).then(async ({ data }) => {
      const text = as === 'text' ? await data.text() : undefined
      if (gone) return
      if (as === 'pdf') made = URL.createObjectURL(new Blob([data], { type: 'application/pdf' }))
      setBody({ url, blob: made, text })
    }, () => { if (!gone) setBody({ url, failed: true }) })
    return () => {
      gone = true
      if (made) URL.revokeObjectURL(made)
    }
  }, [url, as])
  return body.url === url ? body : undefined
}

export default function FileView(p: RendererProps) {
  const compact = useCompact()
  const [large, setLarge] = useState(false)
  const [broken, setBroken] = useState('')
  const file = p.props.file as FileRef | null | undefined
  const height = Number(p.props.height ?? 480)
  const url = file?.id ? fileUrl(String(p.props.entity ?? ''), String(p.props.record ?? ''), String(p.props.field ?? ''), file.id) : ''
  const view = url ? viewOf(file?.contentType, compact, p.props.small === true) : 'none'
  const body = useBody(url, view === 'pdf' || view === 'text' ? view : undefined)
  if (!file || view === 'none') return null
  const opens = view !== 'link' || canOpen(file.contentType)
  const link = (
    <Button component="a" href={url} {...(opens ? { target: '_blank', rel: 'noopener' } : { download: file.name })} size="small" startIcon={opens ? <OpenInNewIcon /> : <DownloadIcon />} sx={{ alignSelf: 'flex-start', maxWidth: 1, overflowWrap: 'anywhere', textTransform: 'none', textAlign: 'left', ...(compact ? { minHeight: TOUCH } : {}) }}>
      {`${opens ? 'Open' : 'Download'} ${file.name}`}
    </Button>
  )
  const failed = broken === url || body?.failed
  return (
    <Stack spacing={1} sx={{ minWidth: 0, ...(p.props.sx as object) }}>
      {failed && <Typography variant="body2" color="text.secondary">This file could not be shown here.</Typography>}
      {view === 'picture' && !failed && (
        <>
          <ButtonBase onClick={() => setLarge(true)} aria-label={`Show ${file.name} larger`} sx={{ borderRadius: 1, overflow: 'hidden', border: 1, borderColor: 'divider', bgcolor: 'action.hover', maxWidth: '100%', alignSelf: 'flex-start' }}>
            <Box component="img" src={url} alt={file.name} onError={() => setBroken(url)} sx={{ display: 'block', maxHeight: height, maxWidth: '100%', objectFit: 'contain' }} />
          </ButtonBase>
          <Dialog open={large} onClose={() => setLarge(false)} fullScreen={compact} maxWidth="lg">
            <ButtonBase onClick={() => setLarge(false)} aria-label="Close the picture" sx={{ display: 'block' }}>
              <Box component="img" src={url} alt={file.name} sx={{ display: 'block', maxWidth: '100%', m: 'auto' }} />
            </ButtonBase>
          </Dialog>
        </>
      )}
      {(view === 'pdf' || view === 'text') && !body && <Skeleton variant="rounded" height={Math.min(height, 240)} />}
      {view === 'pdf' && body?.blob && <Box component="iframe" src={body.blob} title={file.name} sx={{ width: '100%', height, border: 1, borderColor: 'divider', borderRadius: 1 }} />}
      {view === 'text' && body?.text !== undefined && (
        <Box component="pre" tabIndex={0} aria-label={file.name} sx={{ m: 0, p: 1.5, maxHeight: height, overflow: 'auto', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', border: 1, borderColor: 'divider', borderRadius: 1, typography: 'body2' }}>{body.text}</Box>
      )}
      {(view !== 'picture' || failed) && link}
    </Stack>
  )
}
