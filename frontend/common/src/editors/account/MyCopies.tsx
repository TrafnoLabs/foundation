import { useEffect, useState } from 'react'
import { Alert, Button, List, ListItem, ListItemText, Stack, Typography } from '@mui/material'
import { Tenants, type TenantExport } from '../../services/Tenants.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { sizeText } from '../../ui/renderers/doc/attachments.ts'
import { copyState, copyTitle, moving } from './copies.ts'

// The copies the person asked for (forge 88k-11), each theirs alone and to be
// downloaded until its 7 days are over
function MyCopies({ copies, onChange }: { copies: TenantExport[]; onChange: () => void }) {
  const [error, setError] = useState<string>()
  const busy = copies.some(moving)
  useEffect(() => {
    if (!busy) return
    const t = setInterval(onChange, 3000)
    return () => clearInterval(t)
  }, [busy, onChange])

  // The browser downloads by itself, without the client's renewal of the
  // session, so that is renewed first and a copy that is gone is noticed here
  const download = async (id: string) => {
    setError(undefined)
    try {
      const now = await Tenants.exports()
      onChange()
      if (!now.exports.some((e) => e.id === id && e.state === 'ready')) return setError('Its 7 days are over. Ask for a new copy.')
      const a = document.createElement('a')
      a.href = Tenants.exportUrl(id)
      a.download = ''
      a.click()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <Stack spacing={1}>
      <Typography variant="subtitle1" component="h3">Your copies</Typography>
      {error && <Alert severity="error" onClose={() => setError(undefined)}>{error}</Alert>}
      <List dense disablePadding aria-label="Your copies">
        {copies.map((e) => (
          <ListItem key={e.id} disableGutters sx={{ gap: 1 }}>
            <ListItemText
              primary={copyTitle(e)}
              secondary={e.state === 'ready' ? <>{sizeText(e.size ?? 0)}, until <TimeStamp value={e.until} format="date" variant="body2" /></> : copyState(e)}
              slotProps={{ secondary: { component: 'div', color: e.state === 'failed' ? 'error' : undefined } }}
            />
            {e.state === 'ready' && <Button size="small" variant="outlined" aria-label={`Download ${copyTitle(e)}`} onClick={() => void download(e.id)}>Download</Button>}
          </ListItem>
        ))}
      </List>
    </Stack>
  )
}

export default MyCopies
