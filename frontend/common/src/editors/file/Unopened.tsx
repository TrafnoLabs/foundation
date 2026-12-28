import { Alert, Box, Button } from '@mui/material'
import type { ToolbarItem } from './view.ts'

// A file that cannot be shown, and what can still be done with it
function Unopened({ problem, onAgain, actions }: { problem: string; onAgain: () => void; actions: readonly ToolbarItem[] }) {
  return (
    <Box sx={{ p: 2 }}>
      <Alert
        severity="warning"
        action={
          <>
            <Button color="inherit" size="small" onClick={onAgain}>Try again</Button>
            {actions.filter((a) => a.stays).map((a) => <Button key={a.title} color="inherit" size="small" onClick={a.does}>{a.title}</Button>)}
          </>
        }
      >
        {problem}
      </Alert>
    </Box>
  )
}

export default Unopened
