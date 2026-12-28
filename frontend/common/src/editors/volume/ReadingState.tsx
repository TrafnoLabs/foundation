import { Button, Stack, Tooltip, Typography } from '@mui/material'
import type { FileReading } from '../../services/Volume.ts'
import { readingSaid } from './reading.ts'

const colors = { quiet: 'text.secondary', good: 'success.main', warn: 'warning.main' }

// How reading a PDF or Word file stands, on its row (forge 84b-3)
function ReadingState({ reading, name, onAgain }: { reading: FileReading; name: string; onAgain?: () => void }) {
  const { label, hint, tone, again } = readingSaid(reading)
  return (
    <Stack direction="row" sx={{ alignItems: 'center', gap: 0.5 }}>
      <Tooltip title={hint}>
        <Typography variant="caption" sx={{ color: colors[tone] }}>{label}</Typography>
      </Tooltip>
      {again && onAgain && (
        <Button size="small" aria-label={`Try reading ${name} again`} onDoubleClick={(e) => e.stopPropagation()}
          onClick={(e) => { e.stopPropagation(); onAgain() }}>
          Try again
        </Button>
      )}
    </Stack>
  )
}

export default ReadingState
