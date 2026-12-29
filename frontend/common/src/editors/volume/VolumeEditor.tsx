import { useEffect, useRef, useState, type DragEvent, type MouseEvent } from 'react'
import {
  Alert,
  Box,
  CircularProgress,
  IconButton,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  MenuItem,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import CreateNewFolderIcon from '@mui/icons-material/CreateNewFolder'
import DescriptionIcon from '@mui/icons-material/Description'
import FolderIcon from '@mui/icons-material/Folder'
import MoreVertIcon from '@mui/icons-material/MoreVert'
import PictureAsPdfIcon from '@mui/icons-material/PictureAsPdf'
import ArticleIcon from '@mui/icons-material/Article'
import TableChartIcon from '@mui/icons-material/TableChart'
import UploadFileIcon from '@mui/icons-material/UploadFile'
import LibraryBooksIcon from '@mui/icons-material/LibraryBooks'
import NoteAddIcon from '@mui/icons-material/NoteAdd'
import DocumentScannerIcon from '@mui/icons-material/DocumentScanner'
import RefreshIcon from '@mui/icons-material/Refresh'
import FolderBreadcrumbs from '../../components/folders/FolderBreadcrumbs.tsx'
import NameDialog from '../../components/folders/NameDialog.tsx'
import ToolbarAction from '../../components/folders/ToolbarAction.tsx'
import { useFolderListing } from '../../components/folders/useFolderListing.ts'
import { useWorkbenchSubject } from '../../workbench/context/WorkbenchContext.ts'
import type { EditorProps } from '../../workbench/points.ts'
import { Volume, fileTypes, type FileEntry, type FileSpaceResponse, type FolderEntry } from '../../services/Volume.ts'
import { openMarkdown } from '../markdown/openMarkdown.ts'
import { newSheetFrom, takes } from '../sheet/files.ts'
import { openSheet } from '../sheet/openSheet.ts'
import { openDocument } from '../richtext/openDocument.ts'
import { openVolume } from './openVolume.ts'
import type { VolumeObject } from './VolumeObject.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { inGuide } from '../markdown/guides.ts'
import GuidesBar from './GuidesBar.tsx'
import { useGuides } from './useGuides.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { sizeText } from '../../ui/renderers/doc/attachments.ts'
import { log } from '../../logging/index.ts'
import AddingFiles from './AddingFiles.tsx'
import FileMenu, { type MenuAt } from './FileMenu.tsx'
import ReadingState from './ReadingState.tsx'
import { ReadScan, ScanSettings } from './ScanDialogs.tsx'
import { openFile } from '../file/openFile.ts'
import { useAddingFiles } from './useAddingFiles.ts'

type Entry = { folder: FolderEntry; file?: undefined } | { folder?: undefined; file: FileEntry }

function fileLabel(name: string, type: string): string {
  const fileType = fileTypes.find((t) => t.type === type)
  return fileType ? `${name}${fileType.extension}` : name
}

const icons: Record<string, typeof DescriptionIcon> = { pdf: PictureAsPdfIcon, word: ArticleIcon, sheet: TableChartIcon }

const ACCEPT = '.pdf,.docx,application/pdf'
const SHEETS = '.xlsx,.xlsm,.csv,.tsv'

const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer.types).includes('Files')

// Whether a file is one somebody added as it is, rather than one edited here
const added = (type: string) => fileTypes.some((t) => t.type === type && !t.editable)

function FileIcon({ type }: { type: string }) {
  const Icon = icons[type] ?? DescriptionIcon
  return <Icon />
}

// Browses one volume: open subfolders, make folders and files, and add PDF
// and Word files (forge 84b-2), dropped or chosen. An Excel or .csv file
// becomes a spreadsheet (forge 80a-4).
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
  const mayChange = listing.writes && !listing.readOnly
  const why = listing.readOnly ? ': this Library is read only' : listing.writes ? '' : ': you may only read this Library'

  const adding = useAddingFiles(listing.refresh)
  const [menu, setMenu] = useState<MenuAt>()
  const [scanning, setScanning] = useState<FileEntry>() // to have read, once its cost was seen
  const [scanRule, setScanRule] = useState(false)
  const scans = mayChange && !listing.closed
  const [over, setOver] = useState(false)
  const picker = useRef<HTMLInputElement>(null)
  const replacer = useRef<HTMLInputElement>(null)
  const replacing = useRef<FileEntry>(undefined)
  const [space, setSpace] = useState<FileSpaceResponse>()
  // How much the tenant's files take, and the largest taken: asked again when this folder's change
  const uploaded = listing.files.filter((f) => !fileTypes.find((t) => t.type === f.type)?.editable).map((f) => `${f.name} ${f.size}`).join()
  useEffect(() => {
    let current = true
    Volume.fileSpace()
      .then((s) => current && setSpace(s))
      .catch((err: unknown) => log.In('kb').fromError(err).debug('cannot read how much the files take'))
    return () => {
      current = false
    }
  }, [uploaded])
  const [reading, setReading] = useState(false)
  const addFiles = (files: File[]) => {
    const others = files.filter((f) => !takes(f))
    if (others.length) adding.add(others, path, listing.files, space?.maxFile)
    const sheets = files.filter(takes)
    if (!sheets.length) return
    setReading(true)
    void listing.run(async () => {
      for (const f of sheets) await newSheetFrom(registry, path, f)
    }).finally(() => setReading(false))
  }
  const replaceWith = (file?: File) => {
    const old = replacing.current
    if (file && old) adding.add([file], path, listing.files, space?.maxFile, fileLabel(old.name, old.type))
  }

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
    <Stack
      sx={{ height: '100%', minHeight: 0, outline: over ? 2 : 0, outlineStyle: 'dashed', outlineColor: 'primary.main', outlineOffset: -4 }}
      onDragOver={(e) => { if (hasFiles(e)) { e.preventDefault(); e.dataTransfer.dropEffect = mayChange ? 'copy' : 'none'; setOver(mayChange) } }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false) }}
      onDrop={(e) => { if (hasFiles(e)) { e.preventDefault(); setOver(false); if (mayChange) addFiles(Array.from(e.dataTransfer.files)) } }}
    >
      <input ref={picker} type="file" hidden multiple accept={`${ACCEPT},${SHEETS}`} aria-label="Files to add"
        onChange={(e) => { const f = Array.from(e.target.files ?? []); e.target.value = ''; addFiles(f) }} />
      <input ref={replacer} type="file" hidden accept={ACCEPT} aria-label="The file to replace it with"
        onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; replaceWith(f) }} />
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
        <ToolbarAction title={`New folder${why}`} disabled={!mayChange} onClick={() => setDialog('folder')}>
          <CreateNewFolderIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction title={`New file${why}`} disabled={!mayChange} onClick={() => setDialog('file')}>
          <NoteAddIcon fontSize="small" />
        </ToolbarAction>
        {mayChange && (
          <ToolbarAction title="Add PDF, Word, Excel and .csv files" disabled={reading} onClick={() => picker.current?.click()}>
            {reading ? <CircularProgress size={18} /> : <UploadFileIcon fontSize="small" />}
          </ToolbarAction>
        )}
        {scans && (
          <ToolbarAction title={listing.scans ? 'Scanned files are read as they arrive' : 'Read scanned files as they arrive'} onClick={() => setScanRule(true)}>
            <DocumentScannerIcon fontSize="small" color={listing.scans ? 'primary' : 'inherit'} />
          </ToolbarAction>
        )}
      </Stack>

      {listing.error && (
        <Alert severity="error" onClose={listing.clearError} sx={{ m: 1 }}>
          {listing.error}
        </Alert>
      )}

      {subfolders.length === 0 && <GuidesBar guides={guides} />}

      <Box sx={{ flexGrow: 1, overflow: 'auto' }}>
        {needed && <ListSearchBox {...box} label="Search this folder" sx={{ px: 2, pt: 1 }} />}
        {empty ? (
          <Typography color="text.secondary" sx={{ p: 2 }}>
            {mayChange ? 'Empty folder. Drop PDF, Word, Excel and .csv files here to add them.' : 'Empty folder'}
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
                    secondary={entry.isVolume ? 'Library' : undefined}
                  />
                </ListItemButton>
              ) : (
                <ListItemButton
                  key={`file:${file.name}:${file.type}`}
                  selected={selected === `file:${file.name}:${file.type}`}
                  onClick={() => setSelected(`file:${file.name}:${file.type}`)}
                  onContextMenu={(e: MouseEvent) => {
                    if (!added(file.type)) return
                    e.preventDefault()
                    setSelected(`file:${file.name}:${file.type}`)
                    setMenu({ file, position: { top: e.clientY, left: e.clientX } })
                  }}
                  onDoubleClick={() => {
                    if (file.type === 'markdown') void listing.run(() => openMarkdown(registry, [...path, file.name], file.type))
                    else if (file.type === 'document') void listing.run(() => openDocument(registry, [...path, file.name]))
                    else if (file.type === 'sheet') void listing.run(() => openSheet(registry, [...path, file.name]))
                    else openFile(registry, [...path, file.name], file.type)
                  }}
                >
                  <ListItemIcon>
                    <FileIcon type={file.type} />
                  </ListItemIcon>
                  <ListItemText primary={fileLabel(file.name, file.type)} slotProps={{ primary: { noWrap: true } }} />
                  <Stack direction="row" sx={{ alignItems: 'center', gap: 2, pl: 1, whiteSpace: 'nowrap' }}>
                    {file.reading && (
                      <ReadingState reading={file.reading} name={fileLabel(file.name, file.type)}
                        onAgain={mayChange ? () => void listing.run(() => Volume.readAgain({ path: { folders: [...path, file.name] }, type: file.type })) : undefined}
                        onScan={scans && file.type === 'pdf' ? () => setScanning(file) : undefined}
                        onStop={mayChange ? () => void listing.run(() => Volume.stopScan([...path, file.name])) : undefined} />
                    )}
                    <Typography variant="caption" color="text.secondary">{sizeText(file.size)}</Typography>
                    {file.modifiedAt && <TimeStamp value={file.modifiedAt} />}
                    {/* the same width on every row, so sizes and dates line up */}
                    <Box sx={{ width: 34 }}>
                      {added(file.type) && (
                        <Tooltip title="More">
                          <IconButton size="small" aria-label={`More: ${fileLabel(file.name, file.type)}`}
                            onDoubleClick={(e) => e.stopPropagation()}
                            onClick={(e) => { e.stopPropagation(); setMenu({ file, anchor: e.currentTarget }) }}>
                            <MoreVertIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      )}
                    </Box>
                  </Stack>
                </ListItemButton>
              ),
            )}
          </List>
        )}
      </Box>

      {space && space.files > 0 && (
        <Typography variant="caption" color="text.secondary" sx={{ px: 2, py: 0.5, borderTop: 1, borderColor: 'divider' }}>
          {`PDF and Word files in all your Libraries: ${space.files}, ${sizeText(space.bytes)}`}
        </Typography>
      )}
      <AddingFiles adding={adding} />
      <FileMenu at={menu} folder={path} writes={mayChange} onClose={() => setMenu(undefined)} run={listing.run}
        onOpen={(file) => openFile(registry, [...path, file.name], file.type)}
        onScan={scans ? setScanning : undefined}
        onReplace={(file) => { replacing.current = file; replacer.current?.click() }} />

      {scanning && (
        <ReadScan name={fileLabel(scanning.name, scanning.type)} path={[...path, scanning.name]} onClose={() => setScanning(undefined)}
          onRead={() => { setScanning(undefined); void listing.run(() => Volume.startScan([...path, scanning.name])) }} />
      )}
      {scanRule && (
        <ScanSettings name={object.name} rule={listing.scans} onClose={() => setScanRule(false)}
          onSave={(pages) => { setScanRule(false); void listing.run(() => Volume.setScanRule(object.path, pages)) }} />
      )}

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
