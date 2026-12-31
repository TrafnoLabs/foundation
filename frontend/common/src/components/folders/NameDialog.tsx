import { useState, type ReactNode } from 'react'
import {
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  TextField,
} from '@mui/material'

// Asks for a name; children add further fields
function NameDialog({
  open,
  title,
  onClose,
  onCreate,
  initial = '',
  action = 'Create',
  children,
}: {
  open: boolean
  title: string
  onClose: () => void
  onCreate: (name: string) => void
  initial?: string // the name it opens with, for a rename
  action?: string
  children?: ReactNode
}) {
  const [name, setName] = useState(initial)
  const valid = name.trim() !== ''

  const submit = () => {
    if (!valid) return
    onCreate(name.trim())
    setName('')
  }

  return (
    <Dialog open={open} onClose={onClose}>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent>
        <TextField
          autoFocus
          fullWidth
          margin="dense"
          label="Name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return
            event.preventDefault() // or it presses the button that gets the focus back
            submit()
          }}
        />
        {children}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button onClick={submit} disabled={!valid}>
          {action}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default NameDialog
