import { useState } from 'react'
import {
  Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, FormGroup, List, ListItem, ListItemText, Typography,
} from '@mui/material'
import { BusyTimes, type BusyBusiness, type BusySide } from '../../services/BusyTimes.ts'
import { shownBy } from './busyText.ts'

// Which businesses see when the person is busy in their personal tenant, by
// which of its calendars (forge 79c-2). Nobody sees it until they choose.
export function BusyTimesOf({ side, act }: { side: BusySide; act: (done: string | undefined, op: () => Promise<unknown>) => Promise<boolean> }) {
  const [choosing, setChoosing] = useState<{ business: BusyBusiness; calendars: string[] }>()
  if (!side.businesses.length || !side.calendars.length) return null
  const save = (business: BusyBusiness, calendars: string[]) => {
    setChoosing(undefined)
    void act(calendars.length ? `${business.name} sees when you are busy.` : `${business.name} no longer sees when you are busy.`, () => BusyTimes.share(side.id, business.id, calendars))
  }
  const { business, calendars = [] } = choosing ?? {}
  return (
    <Box sx={{ mt: 1 }} role="group" aria-label="When you are busy">
      <Typography variant="subtitle2" component="h3">When you are busy</Typography>
      <Typography variant="body2" color="text.secondary">A business you work with can see the times you are busy here, so that nobody there plans over them. It sees “Busy”, and nothing else.</Typography>
      <List dense disablePadding>
        {side.businesses.map((b) => (
          <ListItem key={b.id} disableGutters>
            <ListItemText primary={b.name} secondary={b.problem && !b.calendars.length ? b.problem : shownBy(b, side.calendars)} />
            {(!b.problem || b.calendars.length > 0) && (
              <Button size="small" aria-label={`Choose what ${b.name} sees`} onClick={() => setChoosing({ business: b, calendars: b.calendars.filter((id) => side.calendars.some((c) => c.id === id)) })}>
                {b.calendars.length ? 'Change…' : 'Show…'}
              </Button>
            )}
          </ListItem>
        ))}
      </List>
      <Dialog open={!!business} onClose={() => setChoosing(undefined)} maxWidth="xs" fullWidth>
        {business && (
          <>
            <DialogTitle>Show {business.name} when you are busy?</DialogTitle>
            <DialogContent>
              <Typography variant="body2">Whoever uses Calendar at {business.name} sees when you are busy by the calendars you choose, for the next half year. Not what it is, where or with whom, nor where the times come from.</Typography>
              <FormGroup sx={{ my: 1 }}>
                {side.calendars.map((c) => (
                  <FormControlLabel
                    key={c.id} label={c.name}
                    control={<Checkbox checked={calendars.includes(c.id)} onChange={(_, on) => setChoosing({ business, calendars: on ? [...calendars, c.id] : calendars.filter((id) => id !== c.id) })} />}
                  />
                ))}
              </FormGroup>
              <Typography variant="body2" color="text.secondary">You can stop at any time, and the times are then taken away there. They are also taken away when you leave {business.name}.</Typography>
            </DialogContent>
            <DialogActions>
              {business.calendars.length > 0 && <Button color="error" sx={{ mr: 'auto' }} onClick={() => save(business, [])}>Stop showing</Button>}
              <Button onClick={() => setChoosing(undefined)}>Cancel</Button>
              <Button variant="contained" disabled={!calendars.length} onClick={() => save(business, calendars)}>Show</Button>
            </DialogActions>
          </>
        )}
      </Dialog>
    </Box>
  )
}
