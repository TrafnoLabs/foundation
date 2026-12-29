import { Alert, Checkbox, FormControlLabel, Stack, Typography } from '@mui/material'
import type { HeldTenant, LeavingResponse } from '../services/Identity.ts'
import { inTheWay, settled } from './leaving.ts'

// What deleting an account does (forge 88k-9): what goes, what stays, and
// the tenants the person alone owns, each ticked to go with it. Shown in
// Account and by the mailed link.
export function Settle({ look, chosen, onChange, disabled }: { look: LeavingResponse; chosen: string[]; onChange: (ids: string[]) => void; disabled?: boolean }) {
  const line = (t: HeldTenant) => {
    const others = t.people ? ` ${t.people} other ${t.people === 1 ? 'person is' : 'people are'} in it and can no longer open it.` : ''
    return `Delete ${t.name}${t.personal ? ', your personal tenant,' : ''} and everything in it.${others}`
  }
  return (
    <Stack spacing={2}>
      <Typography variant="body2">
        Your account closes at once: you are signed out everywhere, and nothing runs as you. You have seven days to change your mind. Then what is yours is removed for good.
      </Typography>
      <Typography variant="body2">
        <strong>What goes:</strong> your chats, your connected accounts and their mail, your calendar, your private notes and settings, your profile, and your name, address and password.
      </Typography>
      <Typography variant="body2">
        <strong>What stays:</strong> what you wrote or made in tenants you share with others, such as documents, messages and tasks. It says <em>Deleted person</em> where your name was. If you paid for a plan, its seller keeps the invoices and your agreement to pay.
      </Typography>
      {look.lastAdmin && <Alert severity="warning">You are the only Super Administrator. Make somebody else one first, in Administration › Users.</Alert>}
      {look.tenants.filter((t) => inTheWay(t)).map((t) => <Alert key={t.id} severity="warning">{inTheWay(t)}</Alert>)}
      {look.tenants.some((t) => !inTheWay(t)) && (
        <Stack spacing={0.5}>
          <Typography variant="body2">Nobody else owns these. Tick each to delete it with your account, or make somebody else its Owner first.</Typography>
          {look.tenants.filter((t) => !inTheWay(t)).map((t) => (
            <FormControlLabel
              key={t.id}
              control={<Checkbox checked={chosen.includes(t.id)} disabled={disabled} onChange={(e) => onChange(e.target.checked ? [...chosen, t.id] : chosen.filter((id) => id !== t.id))} />}
              label={<Typography variant="body2">{line(t)}</Typography>}
              sx={{ alignItems: 'flex-start', '& .MuiCheckbox-root': { mt: -1 } }}
            />
          ))}
        </Stack>
      )}
      {!settled(look, chosen) && !look.lastAdmin && !look.tenants.some((t) => inTheWay(t)) && (
        <Typography variant="body2" color="text.secondary">Your account can be deleted once each of them is ticked or has another Owner.</Typography>
      )}
    </Stack>
  )
}
