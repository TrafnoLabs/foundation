// voice.line (forge 63c-3): this window's end of a phone call. The window
// the person is in takes a call that is starting: it asks for the
// microphone, says so (take), joins with the token the page then gives it,
// and says that the number can be rung (ready). Any other window of theirs
// only says where the sound is.

import { lazy, Suspense, useEffect, useState, useSyncExternalStore } from 'react'
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Stack, Tooltip, Typography } from '@mui/material'
import MicIcon from '@mui/icons-material/Mic'
import MicOffIcon from '@mui/icons-material/MicOff'
import TuneIcon from '@mui/icons-material/Tune'
import type { RendererProps } from '../ui/points.ts'
import { windowTag } from '../ui/windowTag.ts'
import { clock, type Told } from './line.ts'
import type { CallState } from './points.ts'
import { line } from './thisLine.ts'

const VoiceDevices = lazy(() => import('./VoiceDevices.tsx'))

const str = (v: unknown) => (typeof v === 'string' ? v : '')

export default function VoiceLine({ props, emit }: RendererProps) {
  const call = str(props.call)
  const state = str(props.state) as CallState
  const client = str(props.client)
  const provider = str(props.provider)
  const token = str(props.token)
  const since = str(props.since)
  const here = useSyncExternalStore(line.subscribe, line.getState)
  const mine = client.endsWith(`-${windowTag.get()}`)
  const going = call !== '' && state !== '' && state !== 'ended'

  const take = () => {
    const tell: Told = { take: () => emit('take', { window: windowTag.get() }), ready: () => emit('ready', {}), refused: (reason) => emit('refused', { reason }) }
    void line.ask(call, tell)
  }
  useEffect(() => {
    // Only the window the person is looking at, which is where they pressed
    if (going && state === 'starting' && client === '' && document.hasFocus()) take()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [call, going, state, client])
  useEffect(() => {
    if (!going || !mine || !token) return
    void line.join(call, provider, client, token, { take: () => {}, ready: () => emit('ready', {}), refused: (reason) => emit('refused', { reason }) })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [call, going, mine, provider, client, token])
  useEffect(() => {
    // The call is over, was let go of, or went to another window
    if (!going || (client !== '' && !mine)) line.leave()
    else line.hear(call, state)
  }, [call, going, state, client, mine])

  useEffect(() => line.shown(), [])

  const [now, setNow] = useState(() => Date.now())
  const ticking = state === 'answered' && since !== ''
  useEffect(() => {
    if (!ticking) return
    const id = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [ticking])

  if (!going) return null
  const time = ticking && (
    <Typography variant="body2" sx={{ fontVariantNumeric: 'tabular-nums' }} aria-label="How long you have talked">
      {clock(since, now)}
    </Typography>
  )
  if (client === '' && here.call !== call)
    return (
      <Button size="small" variant="outlined" startIcon={<MicIcon />} onClick={take}>
        Talk in this window
      </Button>
    )
  if (client !== '' && !mine)
    return (
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        {time}
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          The sound is in your other window
        </Typography>
      </Stack>
    )
  if (here.status === 'lost' || here.call !== call)
    return (
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        {time}
        <Typography variant="body2" sx={{ color: 'error.main' }}>
          {here.call === call && here.why ? here.why : 'The sound was lost when this page was loaded again. Hang up and call again.'}
        </Typography>
        <DevicesButton />
      </Stack>
    )
  return (
    <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
      {time}
      <Button size="small" variant={here.muted ? 'contained' : 'outlined'} color={here.muted ? 'warning' : 'primary'} startIcon={here.muted ? <MicOffIcon /> : <MicIcon />} aria-pressed={here.muted} onClick={() => line.mute(!here.muted)}>
        {here.muted ? 'Unmute' : 'Mute'}
      </Button>
      <DevicesButton />
    </Stack>
  )
}

// The microphone and the speaker, changed while the call goes on
function DevicesButton() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Tooltip title="Microphone and speaker">
        <IconButton size="small" aria-label="Microphone and speaker" onClick={() => setOpen(true)}>
          <TuneIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Dialog open={open} onClose={() => setOpen(false)} fullWidth maxWidth="xs">
        <DialogTitle>Microphone and speaker</DialogTitle>
        <DialogContent sx={{ '&&': { pt: 1 } }}>
          <Suspense fallback={null}>
            <VoiceDevices />
          </Suspense>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpen(false)}>Done</Button>
        </DialogActions>
      </Dialog>
    </>
  )
}
