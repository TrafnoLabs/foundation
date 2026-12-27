import { FormControlLabel, Stack, Switch, Typography } from '@mui/material'
import { log } from '../../logging/index.ts'
import type { Guides } from './useGuides.ts'

// Says that guides of applications that are not installed are hidden, with
// the switch that shows them; nothing when there are none
function GuidesBar({ guides }: { guides: Guides }) {
  const { others, every, setEvery } = guides
  if (others.length === 0) return null
  const n = others.length === 1 ? '1 guide of an application' : `${others.length} guides of applications`
  return (
    <Stack
      direction="row"
      sx={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', columnGap: 2, px: 2, py: 0.5, borderBottom: 1, borderColor: 'divider' }}
    >
      <Typography variant="body2" color="text.secondary">
        {`${n} you don't have installed ${others.length === 1 ? 'is' : 'are'} ${every ? 'shown too.' : 'hidden.'}`}
      </Typography>
      <FormControlLabel
        control={
          <Switch
            size="small"
            checked={every}
            onChange={(_, on) => void setEvery(on).catch((err: unknown) => log.fromError(err).error('cannot save which guides are shown'))}
          />
        }
        label={<Typography variant="body2">Show all guides</Typography>}
      />
    </Stack>
  )
}

export default GuidesBar
