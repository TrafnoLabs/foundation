import { useRef, useState, type DragEvent } from 'react'
import {
  Alert,
  Box,
  CircularProgress,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  MenuItem,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import CreateNewFolderIcon from '@mui/icons-material/CreateNewFolder'
import DescriptionIcon from '@mui/icons-material/Description'
import FolderIcon from '@mui/icons-material/Folder'
import LibraryBooksIcon from '@mui/icons-material/LibraryBooks'
import UploadFileIcon from '@mui/icons-material/UploadFile'
import NoteAddIcon from '@mui/icons-material/NoteAdd'
import RefreshIcon from '@mui/icons-material/Refresh'
import FolderBreadcrumbs from '../../components/folders/FolderBreadcrumbs.tsx'
import NameDialog from '../../components/folders/NameDialog.tsx'
import ToolbarAction from '../../components/folders/ToolbarAction.tsx'
import { useFolderListing } from '../../components/folders/useFolderListing.ts'
import { useWorkbenchSubject } from '../../workbench/context/WorkbenchContext.ts'
import type { EditorProps } from '../../workbench/points.ts'
import { Volume, fileTypes, type FileEntry, type FolderEntry } from '../../services/Volume.ts'
import { openMarkdown } from '../markdown/openMarkdown.ts'
import { accepts, newSheetFrom, takes } from '../sheet/files.ts'
import { openSheet } from '../sheet/openSheet.ts'
import { openDocument } from '../richtext/openDocument.ts'
import { openVolume } from './openVolume.ts'
import type { VolumeObject } from './VolumeObject.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { inGuide } from '../markdown/guides.ts'
import GuidesBar from './GuidesBar.tsx'
import { useGuides } from './useGuides.ts'

type Entry = { folder: FolderEntry; file?: undefined } | { folder?: undefined; file: FileEntry }

function fileLabel(name: string, type: string): string {
  const fileType = fileTypes.find((t) => t.type === type)
  return fileType ? `${name}${fileType.extension}` : name
}

// Browses one volume: open subfolders, and make folders and files
function VolumeEditor({ object, registry, tabId }: EditorProps<VolumeObject>) {
  const [subfolders, setSubfolders] = useState<string[]>([])
  const [selected, setSelected] = useState<string>()
  useWorkbenchSubject(
    tabId,
    { type: 'volume', id: object.tsid, label: object.name, summary: `/${[...object.path, ...subfolders].join('/')}` },
    { selection: selected ? { items: [selected.split(':')[1]] } : undefined },
  )
  const [dialog, setDialog] = useState<'folder' | 'file'>()
  const [fileType, setFileType] = useState<string>(fileTypes[0].type)
  const path = [...object.path, ...subfolders]
  const listing = useFolderListing(path)

  const navigate = (next: string[]) => {
    setSubfolders(next)
    setSelected(undefined)
    listing.clearError()
    box.onQuery('')
  }

  const makeFolder = (name: string) => {
    setDialog(undefined)
    void listing.run(() => Volume.makeFolder({ path: { folders: [...path, name] } }))
  }

  const createFile = (name: string) => {
    setDialog(undefined)
    void listing.run(() =>
      Volume.createFile({ path: { folders: [...path, name] }, type: fileType }),
    )
  }

  // An Excel or .csv file, chosen or dropped here, becomes a spreadsheet of this folder
  const picker = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const [reading, setReading] = useState(false)
  const bringIn = (files: File[]) => {
    if (!files.length || reading) return
    setReading(true)
    void listing.run(async () => {
      const wrong = files.find((f) => !takes(f))
      if (wrong) throw new Error(`${wrong.name} is neither an Excel file (.xlsx) nor a .csv file`)
      for (const f of files) await newSheetFrom(registry, path, f)
    }).finally(() => setReading(false))
  }
  const holdsFiles = (e: DragEvent) => !listing.readOnly && Array.from(e.dataTransfer.types).includes('Files')

  // The documentation's guides of applications that are not installed are left out of its top (forge 170j-12)
  const guides = useGuides(object.path)
  const listed = ({ name }: { name: string }) => subfolders.length > 0 || !inGuide(guides.hidden, name)
  const entries: Entry[] = [
    ...listing.folders.filter(listed).map((folder) => ({ folder })),
    ...listing.files.filter(listed).map((file) => ({ file })),
  ]
  const { shown, needed, box } = useListSearch(entries, ({ folder, file }) =>
    folder ? { id: `folder:${folder.name}`, title: folder.name } : { id: `file:${file.name}:${file.type}`, title: file.name, keywords: file.type },
  )
  const empty = entries.length === 0

  return (
    <Stack sx={{ height: '100%', minHeight: 0 }}>
      <Stack
        direction="row"
        sx={{ alignItems: 'center', gap: 1, px: 1, py: 0.5, borderBottom: 1, borderColor: 'divider' }}
      >
        <FolderBreadcrumbs
          rootLabel={object.name}
          folders={subfolders}
          onNavigate={(depth) => navigate(subfolders.slice(0, depth))}
        />
        <ToolbarAction title="Refresh" onClick={listing.refresh}>
          <RefreshIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction title={listing.readOnly ? 'New folder: this Volume is read only' : 'New folder'} disabled={listing.readOnly} onClick={() => setDialog('folder')}>
          <CreateNewFolderIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction title={listing.readOnly ? 'New file: this Volume is read only' : 'New file'} disabled={listing.readOnly} onClick={() => setDialog('file')}>
          <NoteAddIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction title={listing.readOnly ? 'Spreadsheet from an Excel or .csv file: this Volume is read only' : 'Spreadsheet from an Excel or .csv file'} disabled={listing.readOnly || reading} onClick={() => picker.current?.click()}>
          {reading ? <CircularProgress size={18} /> : <UploadFileIcon fontSize="small" />}
        </ToolbarAction>
        <input ref={picker} type="file" hidden accept={accepts} aria-label="Excel or .csv file" onChange={(e) => {
          const files = Array.from(e.target.files ?? [])
          e.target.value = ''
          bringIn(files)
        }} />
      </Stack>

      {listing.error && (
        <Alert severity="error" onClose={listing.clearError} sx={{ m: 1 }}>
          {listing.error}
        </Alert>
      )}

      {subfolders.length === 0 && <GuidesBar guides={guides} />}

      <Box
        sx={{ flexGrow: 1, overflow: 'auto', ...(over ? { outline: 2, outlineStyle: 'dashed', outlineOffset: -4, outlineColor: 'primary.main', bgcolor: 'action.hover' } : {}) }}
        onDragOver={(e) => {
          if (!holdsFiles(e)) return
          e.preventDefault()
          setOver(true)
        }}
        onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node | null) && setOver(false)}
        onDrop={(e) => {
          if (!holdsFiles(e)) return
          e.preventDefault()
          setOver(false)
          bringIn(Array.from(e.dataTransfer.files))
        }}
      >
        {needed && <ListSearchBox {...box} label="Search this folder" sx={{ px: 2, pt: 1 }} />}
        {empty ? (
          <Typography color="text.secondary" sx={{ p: 2 }}>
            Empty folder
          </Typography>
        ) : (
          <List dense>
            {shown.map(({ folder: entry, file }) =>
              entry ? (
                <ListItemButton
                  key={`folder:${entry.name}`}
                  selected={selected === `folder:${entry.name}`}
                  onClick={() => setSelected(`folder:${entry.name}`)}
                  onDoubleClick={() =>
                    entry.isVolume
                      ? void listing.run(() => openVolume(registry, [...path, entry.name]))
                      : navigate([...subfolders, entry.name])
                  }
                >
                  <ListItemIcon>
                    {entry.isVolume ? <LibraryBooksIcon color="primary" /> : <FolderIcon />}
                  </ListItemIcon>
                  <ListItemText
                    primary={entry.name}
                    secondary={entry.isVolume ? 'Volume' : undefined}
                  />
                </ListItemButton>
              ) : (
                <ListItemButton
                  key={`file:${file.name}:${file.type}`}
                  selected={selected === `file:${file.name}:${file.type}`}
                  onClick={() => setSelected(`file:${file.name}:${file.type}`)}
                  onDoubleClick={() => {
                    if (file.type === 'markdown') void listing.run(() => openMarkdown(registry, [...path, file.name], file.type))
                    else if (file.type === 'document') void listing.run(() => openDocument(registry, [...path, file.name]))
                    else if (file.type === 'sheet') void listing.run(() => openSheet(registry, [...path, file.name]))
                  }}
                >
                  <ListItemIcon>
                    <DescriptionIcon />
                  </ListItemIcon>
                  <ListItemText primary={fileLabel(file.name, file.type)} />
                </ListItemButton>
              ),
            )}
          </List>
        )}
      </Box>

      <NameDialog
        open={dialog === 'folder'}
        title="New folder"
        onClose={() => setDialog(undefined)}
        onCreate={makeFolder}
      />
      <NameDialog
        open={dialog === 'file'}
        title="New file"
        onClose={() => setDialog(undefined)}
        onCreate={createFile}
      >
        <TextField
          select
          fullWidth
          margin="dense"
          label="Type"
          value={fileType}
          onChange={(event) => setFileType(event.target.value)}
        >
          {fileTypes.filter((t) => t.editable).map((t) => (
            <MenuItem key={t.type} value={t.type}>
              {t.label} ({t.extension})
            </MenuItem>
          ))}
        </TextField>
      </NameDialog>
    </Stack>
  )
}

export default VolumeEditor
