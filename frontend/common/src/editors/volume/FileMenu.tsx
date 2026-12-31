import { useState } from 'react'
import { Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, Divider, ListItemIcon, ListItemText, Menu, MenuItem } from '@mui/material'
import DeleteIcon from '@mui/icons-material/Delete'
import DocumentScannerIcon from '@mui/icons-material/DocumentScanner'
import DownloadIcon from '@mui/icons-material/Download'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import DriveFileRenameOutlineIcon from '@mui/icons-material/DriveFileRenameOutline'
import RefreshIcon from '@mui/icons-material/Refresh'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import SwapHorizIcon from '@mui/icons-material/SwapHoriz'
import NameDialog from '../../components/folders/NameDialog.tsx'
import { fileTypes, isAdded, Volume, type FileEntry } from '../../services/Volume.ts'
import { Collab } from '../../services/Collab.ts'
import { isPage } from '../files/files.ts'
import { fileGone, fileRenamed } from '../files/used.ts'
import { copyTo, useMayCopy } from '../../copyto/copyTo.ts'
import { readingSaid } from './reading.ts'
import { downloadFile } from './downloadFile.ts'

// Where a file's menu opens: beside its ⋮, or where it was right-clicked
export interface MenuAt {
  file: FileEntry
  anchor?: HTMLElement
  position?: { top: number; left: number }
}

// What can be done with a file in a Volume: one that was added, a PDF or a
// Word file (forge 84b-2), or one made here, which is renamed and deleted
// too, whoever has it open (forge 89n)
function FileMenu({ at, folder, writes: may, onClose, onOpen, onScan, onReplace, run }: {
  at: MenuAt | undefined
  folder: readonly string[]
  writes: boolean
  onClose: () => void
  onOpen: (file: FileEntry) => void // to read it here
  onScan?: (file: FileEntry) => void // to have an AI model read its scanned pages
  onReplace?: (file: FileEntry) => void
  run: (operation: () => Promise<unknown>) => Promise<void>
}) {
  const mayCopy = useMayCopy()
  const wasAdded = !!at && isAdded(at.file.type)
  const writes = may && !!at && !isPage([...folder, at.file.name], at.file.type)
  const [asking, setAsking] = useState<{ what: 'rename' | 'delete'; file: FileEntry }>()
  const path = (file: FileEntry) => ({ folders: [...folder, file.name] })
  const label = (file: FileEntry) => `${file.name}${fileTypes.find((t) => t.type === file.type)?.extension ?? ''}`
  const pick = (does: (file: FileEntry) => void) => () => {
    onClose()
    if (at) does(at.file)
  }
  const rename = async (file: FileEntry, name: string) => {
    const at = { path: path(file), type: file.type, name }
    const to = isAdded(file.type) ? (await Volume.renameFile(at)).file?.name : (await Collab.renameFile(at)).name
    if (to && to !== file.name) fileRenamed(path(file).folders, file.type, to)
  }
  const remove = async (file: FileEntry) => {
    const at = { path: path(file), type: file.type }
    await (isAdded(file.type) ? Volume.deleteFile(at) : Collab.deleteFile(at))
    fileGone(at.path.folders, file.type)
  }
  const done = () => setAsking(undefined)
  const scan = at?.file.type === 'pdf' && at.file.reading ? readingSaid(at.file.reading).scan : undefined
  return (
    <>
      <Menu open={!!at} onClose={onClose} anchorEl={at?.anchor} anchorReference={at?.position ? 'anchorPosition' : 'anchorEl'} anchorPosition={at?.position}>
        <MenuItem onClick={pick(onOpen)}>
          <ListItemIcon><OpenInNewIcon fontSize="small" /></ListItemIcon>
          <ListItemText>Open</ListItemText>
        </MenuItem>
        {mayCopy && (
          <MenuItem onClick={pick((f) => copyTo('file', [...folder, label(f)].join('/')))}>
            <ListItemIcon><ContentCopyIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Copy to another tenant…</ListItemText>
          </MenuItem>
        )}
        {wasAdded && <MenuItem onClick={pick((f) => downloadFile([...folder, f.name], f.type))}>
          <ListItemIcon><DownloadIcon fontSize="small" /></ListItemIcon>
          <ListItemText>Download</ListItemText>
        </MenuItem>}
        {writes && <Divider />}
        {onScan && scan && (
          <MenuItem onClick={pick(onScan)}>
            <ListItemIcon><DocumentScannerIcon fontSize="small" /></ListItemIcon>
            <ListItemText>{scan}</ListItemText>
          </MenuItem>
        )}
        {writes && at?.file.reading && readingSaid(at.file.reading).again && (
          <MenuItem onClick={pick((file) => void run(() => Volume.readAgain({ path: path(file), type: file.type })))}>
            <ListItemIcon><RefreshIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Try reading again</ListItemText>
          </MenuItem>
        )}
        {writes && (
          <MenuItem onClick={pick((file) => setAsking({ what: 'rename', file }))}>
            <ListItemIcon><DriveFileRenameOutlineIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Rename…</ListItemText>
          </MenuItem>
        )}
        {writes && wasAdded && onReplace && (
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
          onCreate={(name) => { done(); void run(() => rename(asking.file, name)) }} />
      )}
      {asking?.what === 'delete' && (
        <Dialog open onClose={done}>
          <DialogTitle>Delete {isAdded(asking.file.type) ? label(asking.file) : asking.file.name}?</DialogTitle>
          <DialogContent>
            <DialogContentText>
              It is deleted for everyone who uses this Library, and this cannot be undone.{isAdded(asking.file.type) ? ' Download it first if you may need it.' : ' Whoever has it open can no longer change it.'}
            </DialogContentText>
          </DialogContent>
          <DialogActions>
            <Button autoFocus onClick={done}>Cancel</Button>
            <Button color="error" onClick={() => { done(); void run(() => remove(asking.file)) }}>Delete</Button>
          </DialogActions>
        </Dialog>
      )}
    </>
  )
}

export default FileMenu
