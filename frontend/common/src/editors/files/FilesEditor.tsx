// Files (forge 89n): the files the person opened last, then every other one
// in the Libraries they may read, and New for a spreadsheet, a document or a
// Markdown file.

import { useEffect, useState, type MouseEvent } from 'react'
import { Alert, Box, Button, Chip, IconButton, LinearProgress, List, ListItemButton, ListItemIcon, ListItemText, ListSubheader, Menu, MenuItem, Stack, Tooltip, Typography } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import MoreVertIcon from '@mui/icons-material/MoreVert'
import { useQuery } from '../../live/index.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { fileTypes } from '../../services/Volume.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import type { EditorProps } from '../../workbench/points.ts'
import { useVolumes } from '../../workspace/volumes.ts'
import { useWorkspace } from '../../workspace/workspaceStore.ts'
import FileIcon from '../volume/FileIcon.tsx'
import FileMenu, { type MenuAt } from '../volume/FileMenu.tsx'
import { openAny } from '../volume/openAny.ts'
import { pathOf, readUsed, splitUsed, startOf, whereOf, type LibraryFile } from './files.ts'
import type { FilesObject } from './FilesObject.ts'
import NewFileDialog, { newKinds, type NewKind } from './NewFileDialog.tsx'

const kinds = [
  { type: '', label: 'All' },
  { type: 'sheet', label: 'Spreadsheets' },
  { type: 'document', label: 'Documents' },
  { type: 'markdown', label: 'Markdown' },
  { type: 'pdf', label: 'PDF' },
  { type: 'word', label: 'Word' },
]
const kindOf = (type: string) => fileTypes.find((t) => t.type === type)?.label ?? type

// The words are looked for by the server, which has every file: not by meaning
const byWords = { allowed: false, on: false, toggle: () => undefined, busy: false, ids: [] }

interface Listed {
  files: LibraryFile[]
  more: boolean
}

export default function FilesEditor({ registry }: EditorProps<FilesObject>) {
  const { workspaces, loaded, failed } = useWorkspace()
  const used = readUsed(workspaces.find((w) => w.isDefault)?.files)
  const [kind, setKind] = useState('')
  const [query, setQuery] = useState('')
  const [search, setSearch] = useState('')
  useEffect(() => {
    const t = setTimeout(() => setSearch(query.trim()), 200)
    return () => clearTimeout(t)
  }, [query])
  // Sorted, so that opening one of them again asks nothing new
  const answer = useQuery<Listed>(loaded || failed ? 'kb.files' : undefined, { kind, search: search.slice(0, 200), paths: [...used].sort() })
  // The list stays while the next is on its way
  const [listed, setListed] = useState<Listed>()
  if (answer.data && answer.data !== listed) setListed(answer.data)
  const { volumes, loading } = useVolumes()

  const [choosing, setChoosing] = useState<HTMLElement>()
  const [making, setMaking] = useState<NewKind>()
  const [menu, setMenu] = useState<{ at?: MenuAt; file: LibraryFile }>() // its dialogs outlive it, so the file stays
  const [error, setError] = useState<string>()
  const run = async (does: () => Promise<unknown>) => {
    setError(undefined)
    try {
      await does()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  const files = listed?.files ?? []
  const { recent, others } = splitUsed(files, used)
  const open = (f: LibraryFile) => void run(() => openAny(registry, pathOf(f), f.type))
  const showMenu = (e: MouseEvent<HTMLElement>, file: LibraryFile, beside: boolean) => {
    e.preventDefault()
    e.stopPropagation()
    const entry = { name: file.name, type: file.type, size: file.size, modifiedAt: file.modified }
    setMenu({ file, at: beside ? { file: entry, anchor: e.currentTarget } : { file: entry, position: { top: e.clientY, left: e.clientX } } })
  }

  const row = (f: LibraryFile) => (
    <ListItemButton key={f.path} onClick={() => open(f)} onContextMenu={(e) => showMenu(e, f, false)} sx={{ gap: 1, minHeight: 52 }}>
      <ListItemIcon sx={{ minWidth: 40 }}><FileIcon type={f.type} /></ListItemIcon>
      <ListItemText primary={f.name} secondary={`${kindOf(f.type)} in ${whereOf(f)}`} slotProps={{ primary: { noWrap: true }, secondary: { noWrap: true } }} />
      <Box sx={{ whiteSpace: 'nowrap', '@container (max-width: 480px)': { display: 'none' } }}><TimeStamp value={f.modified} /></Box>
      <Tooltip title="More">
        <IconButton aria-label={`More: ${f.name}`} onClick={(e) => showMenu(e, f, true)}><MoreVertIcon fontSize="small" /></IconButton>
      </Tooltip>
    </ListItemButton>
  )
  const part = (title: string, of: LibraryFile[]) => of.length > 0 && (
    <List dense disablePadding aria-label={title} subheader={<ListSubheader sx={{ bgcolor: 'background.paper' }}>{title}</ListSubheader>}>{of.map(row)}</List>
  )
  const problem = error ?? answer.error?.message
  const nothing = search || kind ? 'No file like that.' : 'No files yet. Press New to make a spreadsheet, a document or a Markdown file.'

  return (
    <Stack sx={{ height: '100%', minHeight: 0, containerType: 'inline-size' }}>
      <Stack direction="row" sx={{ alignItems: 'center', gap: 1, px: 2, pt: 1.5 }}>
        <ListSearchBox query={query} onQuery={setQuery} meaning={byWords} found={files.length || (query.trim() === search && listed ? 0 : 1)} label="Search files" />
        <Button variant="contained" startIcon={<AddIcon />} aria-haspopup="menu" disabled={loading || !listed} onClick={(e) => setChoosing(e.currentTarget)} sx={{ flexShrink: 0, alignSelf: 'flex-start', minHeight: 40 }}>New</Button>
      </Stack>
      <Stack direction="row" role="group" aria-label="Kind of file" sx={{ gap: 1, px: 2, py: 1, flexWrap: 'wrap' }}>
        {kinds.map((k) => (
          <Chip key={k.type} label={k.label} color={kind === k.type ? 'primary' : 'default'} variant={kind === k.type ? 'filled' : 'outlined'} aria-pressed={kind === k.type} onClick={() => setKind(k.type)} />
        ))}
      </Stack>
      {problem && <Alert severity="error" onClose={error ? () => setError(undefined) : undefined} sx={{ mx: 2, mb: 1 }}>{problem}</Alert>}
      <Box sx={{ height: 4 }}>{answer.loading && <LinearProgress aria-label="Loading" />}</Box>
      <Box sx={{ flexGrow: 1, minHeight: 0, overflow: 'auto' }}>
        {listed && files.length === 0 && <Typography color="text.secondary" sx={{ p: 2 }}>{nothing}</Typography>}
        {part('Recent', recent)}
        {part(recent.length ? 'Other files' : 'All files', others)}
        {listed?.more && <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>These are the files changed last. Search to find an older one.</Typography>}
      </Box>

      <Menu open={!!choosing} anchorEl={choosing} onClose={() => setChoosing(undefined)}>
        {newKinds.map((k) => (
          <MenuItem key={k.type} onClick={() => { setChoosing(undefined); setMaking(k) }} sx={{ minHeight: 44 }}>
            <ListItemIcon><FileIcon type={k.type} fontSize="small" /></ListItemIcon>
            <ListItemText>{k.label}</ListItemText>
          </MenuItem>
        ))}
      </Menu>
      {making && (
        <NewFileDialog kind={making} start={startOf(files, used, volumes)} onClose={() => setMaking(undefined)}
          onMade={async (path, type) => {
            await openAny(registry, path, type)
            setMaking(undefined)
          }} />
      )}
      {menu && (
        <FileMenu at={menu.at} folder={pathOf(menu.file).slice(0, -1)} writes={!!menu.file.writes}
          onClose={() => setMenu({ file: menu.file })} onOpen={() => open(menu.file)} run={run} />
      )}
    </Stack>
  )
}
