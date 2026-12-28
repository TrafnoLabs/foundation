import { useState } from 'react'
import { Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, Divider, ListItemIcon, ListItemText, Menu, MenuItem } from '@mui/material'
import DeleteIcon from '@mui/icons-material/Delete'
import DownloadIcon from '@mui/icons-material/Download'
import DriveFileRenameOutlineIcon from '@mui/icons-material/DriveFileRenameOutline'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import SwapHorizIcon from '@mui/icons-material/SwapHoriz'
import NameDialog from '../../components/folders/NameDialog.tsx'
import { fileTypes, Volume, type FileEntry } from '../../services/Volume.ts'

// Where a file's menu opens: beside its ⋮, or where it was right-clicked
export interface MenuAt {
  file: FileEntry
  anchor?: HTMLElement
  position?: { top: number; left: number }
}

// openFile shows a PDF in the browser's own viewer, and downloads a Word file
export function openFile(folder: readonly string[], file: FileEntry) {
  if (file.type === 'pdf') window.open(Volume.fileUrl([...folder, file.name], file.type, true), '_blank', 'noopener')
  else download(folder, file)
}

function download(folder: readonly string[], file: FileEntry) {
  const a = document.createElement('a')
  a.href = Volume.fileUrl([...folder, file.name], file.type)
  a.download = ''
  a.click()
}

// What can be done with a PDF or Word file in a Volume (forge 84b-2)
function FileMenu({ at, folder, writes, onClose, onReplace, run }: {
  at: MenuAt | undefined
  folder: readonly string[]
  writes: boolean
  onClose: () => void
  onReplace: (file: FileEntry) => void
  run: (operation: () => Promise<unknown>) => Promise<void>
}) {
  const [asking, setAsking] = useState<{ what: 'rename' | 'delete'; file: FileEntry }>()
  const path = (file: FileEntry) => ({ folders: [...folder, file.name] })
  const label = (file: FileEntry) => `${file.name}${fileTypes.find((t) => t.type === file.type)?.extension ?? ''}`
  const pick = (does: (file: FileEntry) => void) => () => {
    onClose()
    if (at) does(at.file)
  }
  const done = () => setAsking(undefined)
  return (
    <>
      <Menu open={!!at} onClose={onClose} anchorEl={at?.anchor} anchorReference={at?.position ? 'anchorPosition' : 'anchorEl'} anchorPosition={at?.position}>
        {at?.file.type === 'pdf' && (
          <MenuItem onClick={pick((f) => openFile(folder, f))}>
            <ListItemIcon><OpenInNewIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Open</ListItemText>
          </MenuItem>
        )}
        <MenuItem onClick={pick((f) => download(folder, f))}>
          <ListItemIcon><DownloadIcon fontSize="small" /></ListItemIcon>
          <ListItemText>Download</ListItemText>
        </MenuItem>
        {writes && <Divider />}
        {writes && (
          <MenuItem onClick={pick((file) => setAsking({ what: 'rename', file }))}>
            <ListItemIcon><DriveFileRenameOutlineIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Rename…</ListItemText>
          </MenuItem>
        )}
        {writes && (
          <MenuItem onClick={pick(onReplace)}>
            <ListItemIcon><SwapHorizIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Replace…</ListItemText>
          </MenuItem>
        )}
        {writes && (
          <MenuItem onClick={pick((file) => setAsking({ what: 'delete', file }))}>
            <ListItemIcon><DeleteIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Delete…</ListItemText>
          </MenuItem>
        )}
      </Menu>
      {asking?.what === 'rename' && (
        <NameDialog open title="Rename file" action="Rename" initial={asking.file.name} onClose={done}
          onCreate={(name) => { done(); void run(() => Volume.renameFile({ path: path(asking.file), type: asking.file.type, name })) }} />
      )}
      {asking?.what === 'delete' && (
        <Dialog open onClose={done}>
          <DialogTitle>Delete {label(asking.file)}?</DialogTitle>
          <DialogContent>
            <DialogContentText>It is deleted for everyone who uses this Volume, and this cannot be undone. Download it first if you may need it.</DialogContentText>
          </DialogContent>
          <DialogActions>
            <Button autoFocus onClick={done}>Cancel</Button>
            <Button color="error" onClick={() => { done(); void run(() => Volume.deleteFile({ path: path(asking.file), type: asking.file.type })) }}>Delete</Button>
          </DialogActions>
        </Dialog>
      )}
    </>
  )
}

export default FileMenu
