// chat.attach (forge 68v-2): the files a form's message will hold, such as
// a new topic's. Its value is their references, kept in the browser until
// the form is sent.

import { useEffect, useRef } from 'react'
import { Box, Stack, Typography } from '@mui/material'
import type { RendererProps } from '../../points.ts'
import { AttachButton, AttachRow } from './AttachRow.tsx'
import { useAttachments } from './useAttachments.ts'

export function ChatAttach(p: RendererProps) {
  const zone = useRef<HTMLDivElement>(null)
  const channel = typeof p.props.channel === 'string' ? p.props.channel : ''
  const attachments = useAttachments({ entity: '', channel, enabled: channel !== '', zone })
  const { refs, waiting, start } = attachments
  const from = JSON.stringify(Array.isArray(p.props.from) ? p.props.from : [])
  useEffect(() => { start(JSON.parse(from)) }, [start, from])
  const setLocal = useRef(p.setLocal)
  setLocal.current = p.setLocal
  const value = JSON.stringify(refs)
  useEffect(() => { setLocal.current('value', JSON.parse(value)) }, [value])
  useEffect(() => { setLocal.current('waiting', waiting) }, [waiting])
  if (!channel) return null
  return (
    <Box ref={zone} data-attach>
      <AttachRow attachments={attachments} />
      <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
        <AttachButton attachments={attachments} />
        <Typography variant="caption" color="text.secondary">Attach pictures, recordings or documents: choose, paste or drop them here.</Typography>
      </Stack>
    </Box>
  )
}

export default ChatAttach
