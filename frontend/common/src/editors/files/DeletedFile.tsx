import { Alert, Button } from '@mui/material'
import type { CollabState } from '../markdown/collab/CollabSession.ts'

// Over an open file that somebody deleted: what is shown is kept nowhere
export default function DeletedFile({ state, onClose }: { state: CollabState; onClose: () => void }) {
  if (!state.gone) return null
  return (
    <Alert severity="warning" action={<Button color="inherit" size="small" onClick={onClose}>Close</Button>}>
      {state.closedReason ?? 'This file was deleted'}
    </Alert>
  )
}
