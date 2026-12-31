// A new spreadsheet, document or Markdown file (forge 89n): its name, and
// the Library and folder it goes in, either of which can be made here.

import { useState, type FormEvent } from 'react'
import {
  Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItemButton, ListItemIcon, ListItemText, Stack, TextField, Typography,
} from '@mui/material'
import CreateNewFolderIcon from '@mui/icons-material/CreateNewFolder'
import FolderIcon from '@mui/icons-material/Folder'
import LibraryAddIcon from '@mui/icons-material/LibraryAdd'
import LibraryBooksIcon from '@mui/icons-material/LibraryBooks'
import FolderBreadcrumbs from '../../components/folders/FolderBreadcrumbs.tsx'
import { useFolderListing } from '../../components/folders/useFolderListing.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { ServiceError } from '../../services/http/client.ts'
import { Volume, type FolderEntry } from '../../services/Volume.ts'
import { cleanBase } from '../volume/adding.ts'
import type { Place } from './files.ts'

export const newKinds = [
  { type: 'sheet', label: 'Spreadsheet', title: 'New spreadsheet', name: 'Spreadsheet' },
  { type: 'document', label: 'Document', title: 'New document', name: 'Document' },
  { type: 'markdown', label: 'Markdown file', title: 'New Markdown file', name: 'Notes' },
] as const
export type NewKind = (typeof newKinds)[number]

const said = (err: unknown) => (err instanceof Error ? err.message : String(err))
const taken = (err: unknown) => err instanceof ServiceError && err.errorCode === 'file_exists'

export default function NewFileDialog({ kind, start, onClose, onMade }: {
  kind: NewKind
  start: Place
  onClose: () => void
  onMade: (path: string[], type: string) => Promise<void>
}) {
  const [place, setPlace] = useState(start)
  const [name, setName] = useState<string>(kind.name)
  const [adding, setAdding] = useState<string>() // the new Library's or folder's name, while it is asked for
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const path = [...place.library, ...place.folders]
  const inside = place.library.length > 0
  const listing = useFolderListing(path)
  const { shown, needed, box } = useListSearch(listing.folders, (f) => ({ id: f.name, title: f.name }))
  const what = inside ? 'folder' : 'Library'

  const go = (next: Place) => {
    setPlace(next)
    setAdding(undefined)
    setError(undefined)
    listing.clearError()
    box.onQuery('')
  }
  const enter = (f: Pick<FolderEntry, 'name' | 'isVolume'>) =>
    go(f.isVolume ? { library: [...path, f.name], folders: [] } : { ...place, folders: [...place.folders, f.name] })
  // Back to a folder above: the Library is kept while still inside it
  const up = (depth: number) =>
    go(depth >= place.library.length && inside ? { ...place, folders: place.folders.slice(0, depth - place.library.length) } : { library: [], folders: path.slice(0, depth) })

  const working = async (does: () => Promise<void>) => {
    setBusy(true)
    setError(undefined)
    try {
      await does()
    } catch (err) {
      setError(said(err))
    }
    setBusy(false)
  }

  const add = () => {
    const clean = cleanBase(adding ?? '')
    if (!clean) return setError(`Give the ${what} a name`)
    void working(async () => {
      const at = { folders: [...path, clean] }
      await Volume.makeFolder({ path: at })
      if (!inside) {
        try {
          await Volume.createVolume({ path: at })
        } catch (err) {
          await Volume.removeFolder({ path: at }).catch(() => undefined) // it is empty, and no Library
          throw err
        }
      }
      enter({ name: clean, isVolume: !inside })
    })
  }

  const create = () => {
    const base = cleanBase(name)
    if (!base) return setError('Give it a name')
    void working(async () => {
      // A name nobody typed is numbered when it is taken
      for (let n = 1; ; n++) {
        const at = [...path, n === 1 ? base : `${base} (${n})`]
        try {
          await Volume.createFile({ path: { folders: at }, type: kind.type })
        } catch (err) {
          if (!taken(err)) throw err
          if (name === kind.name && n < 100) continue
          throw new Error(`There is already a file called “${base}” here`, { cause: err })
        }
        await onMade(at, kind.type)
        return
      }
    })
  }
  const mayAdd = !listing.loading && listing.writes && !listing.readOnly
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    if (adding === undefined && inside && mayAdd) create()
  }

  const told = error ?? listing.error
  const empty = inside ? 'No folders in here. The file goes right here.' : mayAdd ? 'No Library yet. Make your first one here.' : 'There is no Library you may use. Ask an administrator for one.'
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <form onSubmit={submit}>
        <DialogTitle>{kind.title}</DialogTitle>
        <DialogContent>
          <TextField autoFocus fullWidth margin="dense" label="Name" value={name} onChange={(e) => setName(e.target.value)} onFocus={(e) => e.target.select()} />
          <Typography variant="subtitle2" sx={{ mt: 2, mb: 0.5 }}>Where it goes</Typography>
          <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1 }}>
            <Stack direction="row" sx={{ alignItems: 'center', gap: 1, px: 1.5, py: 0.5, minHeight: 44, borderBottom: 1, borderColor: 'divider' }}>
              <FolderBreadcrumbs rootLabel="Libraries" folders={path} onNavigate={up} />
              {mayAdd && adding === undefined && (
                <Button size="small" startIcon={inside ? <CreateNewFolderIcon /> : <LibraryAddIcon />} onClick={() => setAdding('')} sx={{ flexShrink: 0, minHeight: 36 }}>
                  {inside ? 'New folder' : 'New Library'}
                </Button>
              )}
            </Stack>
            {adding !== undefined && (
              <Stack direction="row" sx={{ alignItems: 'center', gap: 1, p: 1 }}>
                <TextField autoFocus fullWidth size="small" label={`Name of the new ${what}`} value={adding} onChange={(e) => setAdding(e.target.value)}
                  onKeyDown={(e) => {
                    // Enter adds it: the form's own does nothing while Create is off
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      if (!busy) add()
                    }
                    if (e.key !== 'Escape') return
                    e.stopPropagation() // the dialog stays
                    setAdding(undefined)
                  }} />
                <Button onClick={() => setAdding(undefined)}>Cancel</Button>
                <Button variant="outlined" disabled={!adding.trim()} onClick={() => !busy && add()}>Add</Button>
              </Stack>
            )}
            <Box sx={{ height: 200, overflow: 'auto' }}>
              {needed && <ListSearchBox {...box} label={inside ? 'Search the folders' : 'Search the Libraries'} sx={{ px: 1.5, pt: 1 }} />}
              {listing.loading || listing.folders.length === 0 ? (
                <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>{listing.loading ? 'Loading…' : empty}</Typography>
              ) : (
                <List dense aria-label={inside ? 'Folders' : 'Libraries'}>
                  {shown.map((f) => (
                    <ListItemButton key={f.name} onClick={() => enter(f)} sx={{ minHeight: 44 }}>
                      <ListItemIcon sx={{ minWidth: 36 }}>{f.isVolume ? <LibraryBooksIcon color="primary" fontSize="small" /> : <FolderIcon fontSize="small" />}</ListItemIcon>
                      <ListItemText primary={f.name} />
                    </ListItemButton>
                  ))}
                </List>
              )}
            </Box>
          </Box>
          {told ? <Alert severity="error" sx={{ mt: 1 }}>{told}</Alert> : (
            <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 1 }}>
              {!inside ? 'Choose a Library, or make one.' : listing.loading || mayAdd ? `It goes in ${path.join(' › ')}, for everybody who uses that Library.` : 'You may only read this Library. Choose another.'}
            </Typography>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={onClose}>Cancel</Button>
          {/* on while it works, or it would lose the focus and Escape with it */}
          <Button type="submit" variant="contained" disabled={adding !== undefined || !inside || !mayAdd || !name.trim()}>Create</Button>
        </DialogActions>
      </form>
    </Dialog>
  )
}
