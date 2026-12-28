import { Button, Stack, Tooltip, Typography } from '@mui/material'
import type { FileReading } from '../../services/Volume.ts'
import { readingSaid } from './reading.ts'

const colors = { quiet: 'text.secondary', good: 'success.main', warn: 'warning.main' }

// How reading a PDF or Word file stands, on its row (forge 84b-3), and the
// one thing to do about it: read it again, have a model read its scanned
// pages, or stop that (forge 84c-2)
function ReadingState({ reading, name, onAgain, onScan, onStop }: {
  reading: FileReading
  name: string
  onAgain?: () => void
  onScan?: () => void
  onStop?: () => void
}) {
  const { label, hint, tone, again, scan, stop } = readingSaid(reading)
  const [does, says, about] = stop
    ? [onStop, 'Stop', `Stop reading ${name}`]
    : scan && onScan
      ? [onScan, scan, `${scan} ${name}`]
      : again
        ? [onAgain, 'Try again', `Try reading ${name} again`]
        : []
  return (
    <Stack direction="row" sx={{ alignItems: 'center', gap: 0.5 }}>
      <Tooltip title={scan && onScan ? `${hint} An AI model can read ${reading.state === 'partly' ? 'the rest' : 'them'}.` : hint}>
        <Typography variant="caption" sx={{ color: colors[tone] }}>{label}</Typography>
      </Tooltip>
      {does && (
        <Button size="small" aria-label={about} onDoubleClick={(e) => e.stopPropagation()}
          onClick={(e) => { e.stopPropagation(); does() }}>
          {says}
        </Button>
      )}
    </Stack>
  )
}

export default ReadingState
