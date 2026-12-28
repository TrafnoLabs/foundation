import { Drawer, List, ListItemButton, ListItemText } from '@mui/material'

// The part of the contents being read stays where it can be seen
const inView = (item: HTMLElement | null) => item?.scrollIntoView({ block: 'nearest' })

// A file's contents, beside it or, on a phone, over it
function Contents({ phone, open, items, here, onClose, onPick }: {
  phone: boolean
  open: boolean
  items: readonly { title: string; level: number; at?: number }[] // at: its page
  here: number // the one being read, -1 for none
  onClose: () => void
  onPick: (i: number) => void
}) {
  const list = (
    <List dense component="nav" aria-label="Contents" sx={{ width: phone ? '80vw' : 260, flexShrink: 0, overflowY: 'auto', borderRight: phone ? 0 : 1, borderColor: 'divider' }}>
      {items.map((o, i) => (
        <ListItemButton
          key={i}
          ref={i === here ? inView : undefined}
          selected={i === here}
          sx={{ pl: 1 + 1.5 * Math.min(o.level, 6) }}
          onClick={() => {
            onPick(i)
            if (phone) onClose()
          }}
        >
          <ListItemText primary={o.title} secondary={o.at} sx={{ display: 'flex', gap: 1, justifyContent: 'space-between' }} slotProps={{ primary: { sx: { overflowWrap: 'anywhere' } } }} />
        </ListItemButton>
      ))}
    </List>
  )
  return phone ? <Drawer open={open} onClose={onClose}>{list}</Drawer> : open && list
}

export default Contents
