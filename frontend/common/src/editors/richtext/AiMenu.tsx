// The ✨ menu (forge 35b-5): Ask AI…, Summarize, Rewrite and Make a
// table, each about the selection (Ask AI… also about the whole document),
// handed to onAsk, which sends the chat the request (aiActions.ts).

import { useState } from 'react'
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Menu, MenuItem, TextField, Tooltip } from '@mui/material'
import AutoAwesomeOutlinedIcon from '@mui/icons-material/AutoAwesomeOutlined'
import type { Editor } from '@tiptap/react'
import { aiActions, type AiRequest } from './aiActions.ts'

// The selected words, or those of the block the cursor is in
export function pickedText(editor: Editor): string {
  const { from, to, $from } = editor.state.selection
  return from === to ? $from.parent.textContent : editor.state.doc.textBetween(from, to, '\n', ' ')
}

export function AiMenu({ editor, onAsk }: { editor: Editor; onAsk(r: AiRequest): void }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const [asking, setAsking] = useState<string>()
  const [instruction, setInstruction] = useState('')
  const selected = () => {
    const { from, to } = editor.state.selection
    return from === to ? '' : editor.state.doc.textBetween(from, to, '\n', ' ')
  }
  const hasText = !editor.state.selection.empty
  const ask = () => {
    if (!instruction.trim()) return
    onAsk({ action: 'ask', text: asking ?? '', instruction: instruction.trim() })
    setAsking(undefined)
    setInstruction('')
  }
  return (
    <>
      <Tooltip title="Ask AI">
        <IconButton size="small" aria-label="Ask AI" onClick={(e) => setAnchor(e.currentTarget)}>
          <AutoAwesomeOutlinedIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
        {aiActions.map((a) => (
          <MenuItem key={a.action} disabled={a.needsText && !hasText} onClick={() => {
            setAnchor(null)
            if (a.action === 'ask') setAsking(selected())
            else onAsk({ action: a.action, text: selected() })
          }}>
            {a.title}
          </MenuItem>
        ))}
      </Menu>
      <Dialog open={asking !== undefined} onClose={() => setAsking(undefined)} fullWidth maxWidth="sm">
        <DialogTitle>{asking ? 'Ask AI about the selection' : 'Ask AI about the document'}</DialogTitle>
        <DialogContent>
          <TextField autoFocus fullWidth multiline minRows={2} margin="dense" placeholder="What should it write or change?"
            value={instruction} onChange={(e) => setInstruction(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault()
                ask()
              }
            }} />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAsking(undefined)}>Cancel</Button>
          <Button variant="contained" disabled={!instruction.trim()} onClick={ask}>Ask</Button>
        </DialogActions>
      </Dialog>
    </>
  )
}
