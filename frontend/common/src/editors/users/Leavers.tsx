import { useEffect, useState } from 'react'
import { List, ListItem, ListItemText, Stack, Typography } from '@mui/material'
import type { Leaver } from '../../services/Users.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

// due tells whether somebody's days are over: the server takes it up within seconds
const due = (l: Leaver) => l.state === 'closed' && Date.parse(l.removeAt) <= Date.now()

function Standing({ l }: { l: Leaver }) {
  const day = (value: string | undefined) => <TimeStamp value={value} format="date" variant="body2" />
  if (l.state === 'asked') return <>Asked by mail {day(l.askedAt)}. Nothing happens unless they say so there; the link works until {day(l.removeAt)}.</>
  if (l.state === 'closed' && !due(l)) return <>Deleted {day(l.askedAt)}{l.onAsk ? ', after being asked' : ''}. They can bring it back until {day(l.removeAt)}; then it is removed by itself.</>
  if (l.state === 'done') return <>Removed {day(l.doneAt)}. Backups keep it until they run out.</>
  if (l.error) return <>Not all of it is removed yet: {l.error} It is tried again by itself.</>
  return <>Being removed{l.step ? `: ${l.step}` : ''}</>
}

// Whose account is deleted, or who was asked (forge 88k-9). Only they can
// bring it back.
function Leavers({ leavers, onLook }: { leavers: Leaver[]; onLook: () => void }) {
  const moving = leavers.some((l) => l.state === 'running' || due(l))
  useEffect(() => {
    if (!moving) return
    const t = setInterval(onLook, 3000)
    return () => clearInterval(t)
  }, [moving, onLook])
  const [all, setAll] = useState(false)
  const shown = all ? leavers : leavers.filter((l) => l.state !== 'done')
  const done = leavers.length - leavers.filter((l) => l.state !== 'done').length
  return (
    <Stack component="section" aria-label="Deleted accounts" sx={{ px: 2, py: 1, borderTop: 1, borderColor: 'divider', maxHeight: '40%', overflow: 'auto', flexShrink: 0 }}>
      <Typography variant="subtitle1" component="h3">Deleted accounts</Typography>
      <List dense disablePadding>
        {shown.map((l) => (
          <ListItem key={l.userId} disableGutters>
            <ListItemText primary={l.name || `Deleted person ${l.userId}`} secondary={<Standing l={l} />} slotProps={{ secondary: { component: 'div' } }} />
          </ListItem>
        ))}
      </List>
      {done > 0 && (
        <Typography component="button" type="button" variant="body2" onClick={() => setAll(!all)} sx={{ alignSelf: 'flex-start', border: 0, bgcolor: 'transparent', color: 'primary.main', cursor: 'pointer', p: 0.5 }}>
          {all ? 'Hide' : 'Show'} {done} removed for good
        </Typography>
      )}
    </Stack>
  )
}

export default Leavers
