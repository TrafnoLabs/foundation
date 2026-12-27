// Puts a picture in the text, or changes the one selected (forge 81d-2):
// the picture itself, what it shows, the line under it, and where it stands
// in a book.

import { useRef, useState } from 'react'
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField } from '@mui/material'
import UploadFileIcon from '@mui/icons-material/UploadFile'
import type { Editor } from '@tiptap/react'
import { useCompact } from '../../ui/compact.ts'
import { picked, put, read, roomFor } from './pictureNode.ts'
import { isAddress, placeOf, PLACES } from './pictures.ts'

export function PictureDialog({ editor, onClose }: { editor: Editor; onClose(): void }) {
  const compact = useCompact()
  const [was] = useState(() => picked(editor))
  const [src, setSrc] = useState(was?.src ?? '')
  const [address, setAddress] = useState('')
  const [alt, setAlt] = useState(was?.alt ?? '')
  const [caption, setCaption] = useState(was?.caption ?? '')
  const [place, setPlace] = useState(placeOf(was?.place))
  const [problem, setProblem] = useState('')
  const [reading, setReading] = useState(false)
  const picker = useRef<HTMLInputElement>(null)

  const choose = async (file: File | undefined) => {
    if (!file) return
    setReading(true)
    setProblem('')
    try {
      setSrc(await read(file))
      setAddress('')
    } catch (err) {
      setProblem((err as Error).message)
    } finally {
      setReading(false)
    }
  }
  const from = address.trim() || src
  const apply = () => {
    if (address.trim() && !isAddress(address)) return setProblem('An address starts with https://')
    const full = roomFor(editor.state.doc, from, was?.src)
    if (full) return setProblem(full)
    const attrs = { src: from, alt: alt.trim() || null, caption: caption.trim() || null, place: place || null }
    if (was) editor.chain().focus().updateAttributes('image', attrs).run()
    else {
      put(editor.view, attrs)
      editor.commands.focus()
    }
    onClose()
  }
  return (
    <Dialog open onClose={onClose} fullScreen={compact} fullWidth maxWidth="sm">
      <DialogTitle>{was ? 'Picture' : 'Add a picture'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <Box onDragOver={(e) => e.preventDefault()} onDrop={(e) => { e.preventDefault(); void choose(e.dataTransfer.files[0]) }}
            sx={{ border: 1, borderStyle: 'dashed', borderColor: 'divider', borderRadius: 1, p: 1.5, display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 1 }}>
            {from && (!address.trim() || isAddress(address)) && <Box component="img" src={from} alt={alt} sx={{ maxWidth: '100%', maxHeight: 220, objectFit: 'contain' }} />}
            <input ref={picker} type="file" hidden accept="image/*" aria-label="Picture file" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; void choose(f) }} />
            <Button startIcon={<UploadFileIcon />} loading={reading} onClick={() => picker.current?.click()} sx={compact ? { minHeight: 44 } : undefined}>{src ? 'Choose another picture' : 'Choose a picture'}</Button>
          </Box>
          {!src && <TextField label="Or its address on the web" value={address} onChange={(e) => setAddress(e.target.value)} helperText="A picture that is only an address cannot go into a published book." />}
          <TextField label="What it shows" value={alt} onChange={(e) => setAlt(e.target.value)} multiline maxRows={4} helperText="Read out to somebody who cannot see it, such as “A ferry in fog, its deck empty”." />
          <TextField label="Caption" value={caption} onChange={(e) => setCaption(e.target.value)} helperText="Printed under it. Leave it empty for none." />
          <TextField select label="In a book" value={place} onChange={(e) => setPlace(placeOf(e.target.value))} slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}>
            {PLACES.map((p) => <MenuItem key={p.id} value={p.id}>{p.name}</MenuItem>)}
          </TextField>
          {problem && <Alert severity="warning">{problem}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        {was && <Button color="error" onClick={() => { editor.chain().focus().deleteSelection().run(); onClose() }} sx={{ mr: 'auto' }}>Remove</Button>}
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!from || reading} onClick={apply}>{was ? 'Save' : 'Add'}</Button>
      </DialogActions>
    </Dialog>
  )
}
