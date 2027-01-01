// voice.devices (forge 099-176): which microphone and speaker this browser
// calls with, a button for the browser to ask for the microphone, and both
// tried before a call is made.

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Button, LinearProgress, MenuItem, Stack, TextField, Typography } from '@mui/material'
import MicIcon from '@mui/icons-material/Mic'
import VolumeUpIcon from '@mui/icons-material/VolumeUp'
import { found, listed, openMicrophone, type Device, type Kind } from './devices.ts'
import { noMicrophone } from './line.ts'
import { canChooseSpeaker, devices, speakerOf } from './thisDevices.ts'

// How loud a microphone is, 0 to 100, until the function it gives is called
function level(stream: MediaStream, tell: (loud: number) => void): () => void {
  const audio = new AudioContext()
  const hears = audio.createAnalyser()
  hears.fftSize = 1024
  audio.createMediaStreamSource(stream).connect(hears)
  const wave = new Float32Array(hears.fftSize)
  const id = window.setInterval(() => {
    hears.getFloatTimeDomainData(wave)
    const rms = Math.sqrt(wave.reduce((sum, v) => sum + v * v, 0) / wave.length)
    tell(Math.min(100, Math.round(rms * 400)))
  }, 80)
  return () => {
    window.clearInterval(id)
    void audio.close()
    for (const t of stream.getTracks()) t.stop()
  }
}

function playNotes() {
  const audio = new AudioContext()
  const to = speakerOf(audio)
  ;[523, 659, 784].forEach((hz, i) => {
    const at = audio.currentTime + 0.1 + i * 0.25
    const gain = audio.createGain()
    gain.gain.setValueAtTime(0.1, at)
    gain.gain.linearRampToValueAtTime(0, at + 0.24)
    gain.connect(to)
    const o = audio.createOscillator()
    o.frequency.value = hz
    o.connect(gain)
    o.start(at)
    o.stop(at + 0.25)
  })
  window.setTimeout(() => void audio.close(), 1500)
}

interface ChoiceProps {
  kind: Kind
  label: string
  there: Device[]
  help?: string
}

function Choice({ kind, label, there, help }: ChoiceProps) {
  const chosen = useSyncExternalStore(devices.subscribe, devices.get)[kind]
  const now = found(chosen, there)
  const away = chosen && !now
  return (
    <TextField
      select
      size="small"
      fullWidth
      label={label}
      value={now?.id ?? (away ? chosen.id : '')}
      onChange={(e) => devices.choose(kind, there.find((d) => d.id === e.target.value))}
      helperText={away ? `${chosen.label || 'The one you chose'} is not connected, so the computer’s own is used.` : help}
      slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}
    >
      <MenuItem value="">The computer’s own</MenuItem>
      {away && <MenuItem value={chosen.id}>{chosen.label || 'The one you chose'} (not connected)</MenuItem>}
      {there.map((d) => (
        <MenuItem key={d.id} value={d.id}>
          {d.label}
        </MenuItem>
      ))}
    </TextField>
  )
}

export default function VoiceDevices() {
  const microphone = useSyncExternalStore(devices.subscribe, devices.get).microphone
  const [all, setAll] = useState<MediaDeviceInfo[]>()
  const [why, setWhy] = useState('')
  const [trying, setTrying] = useState(false)
  const [loud, setLoud] = useState(0)
  const shown = useRef(true)

  const look = useCallback(async () => {
    const found = (await navigator.mediaDevices?.enumerateDevices().catch(() => [])) ?? []
    if (shown.current) setAll(found)
  }, [])
  useEffect(() => {
    shown.current = true
    // oxlint-disable-next-line react/set-state-in-effect
    void look()
    const changed = () => void look()
    navigator.mediaDevices?.addEventListener('devicechange', changed)
    return () => {
      shown.current = false
      navigator.mediaDevices?.removeEventListener('devicechange', changed)
    }
  }, [look])

  // Listens for as long as it is tried, and to another once one is chosen
  useEffect(() => {
    if (!trying) return
    let over = false
    let stop: (() => void) | undefined
    openMicrophone(navigator.mediaDevices, microphone).then(
      (stream) => {
        if (over) return stream.getTracks().forEach((t) => t.stop())
        setWhy('')
        stop = level(stream, setLoud)
        void look() // its name is told only now
      },
      (err: unknown) => {
        if (over) return
        setWhy(noMicrophone(err))
        setTrying(false)
      },
    )
    return () => {
      over = true
      stop?.()
      setLoud(0)
    }
  }, [trying, microphone, look])

  if (!all) return null
  const mics = listed(all, 'microphone')
  const known = mics.length > 0 // a browser names them only once it is allowed
  return (
    <Stack spacing={1.5}>
      {known ? (
        <Choice kind="microphone" label="Microphone" there={mics} />
      ) : (
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          Your browser has to allow the microphone before you can choose one. It asks when you press the button.
        </Typography>
      )}
      {why && (
        <Typography variant="body2" role="alert" sx={{ color: 'error.main' }}>
          {why}
        </Typography>
      )}
      <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
        <Button size="small" variant="outlined" startIcon={<MicIcon />} aria-pressed={trying} onClick={() => setTrying(!trying)}>
          {trying ? 'Stop' : known ? 'Try the microphone' : 'Allow the microphone'}
        </Button>
        {trying && <LinearProgress variant="determinate" value={loud} aria-label="How loud you are" sx={{ flex: 1, minWidth: 80, height: 8, borderRadius: 1, '& .MuiLinearProgress-bar': { transition: 'none' } }} />}
      </Stack>
      {trying && (
        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
          Say something: the bar moves when your microphone hears you.
        </Typography>
      )}
      {canChooseSpeaker && known && <Choice kind="speaker" label="Speaker" there={listed(all, 'speaker')} help="Where you hear the other person. Incoming calls still ring on the computer’s own speaker." />}
      <Button size="small" variant="outlined" startIcon={<VolumeUpIcon />} onClick={playNotes} sx={{ alignSelf: 'flex-start' }}>
        Play a sound
      </Button>
      <Typography variant="caption" sx={{ color: 'text.secondary' }}>
        Kept for this browser on this computer.{!canChooseSpeaker && ' This browser plays calls on the computer’s own speaker.'}
      </Typography>
    </Stack>
  )
}
