// book.preview (forge 81d-2): a book as its readers will have it, in the
// server's own reader (features/reader), beside what is being chosen for it.

import { useEffect, useState } from 'react'
import { Box, Button, Paper } from '@mui/material'
import MenuBookIcon from '@mui/icons-material/MenuBook'
import type { RendererProps } from '../../points.ts'
import { TOUCH, useCompact } from '../../compact.ts'

const WIDTHS: Record<string, number | string> = { phone: 375, tablet: 768, wide: '100%' }

// Typing in a setting changes the book several times a second: it is drawn
// again once that pauses
const PAUSE = 700

export default function BookPreview(p: RendererProps) {
  const compact = useCompact()
  const url = String(p.props.url ?? '')
  const version = String(p.props.version ?? '')
  const [shown, setShown] = useState({ url, version })
  useEffect(() => {
    if (shown.url === url && shown.version === version) return
    const t = setTimeout(() => setShown({ url, version }), shown.url === url ? PAUSE : 0)
    return () => clearTimeout(t)
  }, [url, version, shown])

  // only an address of this server's own: the frame is the app's origin
  if (!url.startsWith('/api/v1/')) return null
  if (compact) {
    return <Button component="a" href={url} target="_blank" rel="noopener" variant="outlined" startIcon={<MenuBookIcon />} sx={{ minHeight: TOUCH, ...(p.props.sx as object) }}>Look at the book</Button>
  }
  const device = String(p.props.device ?? 'phone')
  const small = device === 'phone'
  return (
    <Paper variant="outlined" sx={{ width: WIDTHS[device] ?? 375, maxWidth: '100%', height: Number(p.props.height ?? 640), overflow: 'hidden', borderRadius: small ? 4 : 1, borderWidth: small ? 6 : 1, mx: 'auto', ...(p.props.sx as object) }}>
      <Box component="iframe" key={`${shown.url} ${shown.version}`} src={shown.url} title={`Preview of ${String(p.props.title ?? 'the book')}`} sx={{ width: '100%', height: '100%', border: 0, display: 'block', bgcolor: 'background.paper' }} />
    </Paper>
  )
}
