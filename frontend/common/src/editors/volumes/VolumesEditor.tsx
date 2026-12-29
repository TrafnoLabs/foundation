import { useState } from 'react'
import {
  Alert,
  Box,
  Checkbox,
  FormControlLabel,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  MenuItem,
  Select,
  Stack,
  Typography,
} from '@mui/material'
import CreateNewFolderIcon from '@mui/icons-material/CreateNewFolder'
import DeleteIcon from '@mui/icons-material/Delete'
import FolderIcon from '@mui/icons-material/Folder'
import LibraryAddIcon from '@mui/icons-material/LibraryAdd'
import LibraryBooksIcon from '@mui/icons-material/LibraryBooks'
import PublicIcon from '@mui/icons-material/Public'
import RefreshIcon from '@mui/icons-material/Refresh'
import ShareIcon from '@mui/icons-material/Share'
import FolderBreadcrumbs from '../../components/folders/FolderBreadcrumbs.tsx'
import NameDialog from '../../components/folders/NameDialog.tsx'
import ToolbarAction from '../../components/folders/ToolbarAction.tsx'
import ShareDialog from '../../components/share/ShareDialog.tsx'
import { KnowledgeBase } from '../../services/KnowledgeBase.ts'
import { tenantOf, useCan } from '../../session/permissions.ts'
import { useSession } from '../../session/session.ts'
import { useFolderListing } from '../../components/folders/useFolderListing.ts'
import { log } from '../../logging/index.ts'
import { useWorkbenchSubject } from '../../workbench/context/WorkbenchContext.ts'
import type { EditorProps } from '../../workbench/points.ts'
import { dataClasses, Volume, type DataClass, type FolderEntry } from '../../services/Volume.ts'
import { openVolume } from '../volume/openVolume.ts'
import type { VolumesObject } from './VolumesObject.ts'
import { useVolumes, type VolumeItem } from '../../workspace/volumes.ts'
import { kindVolume } from '../../workspace/context.ts'
import { useActiveKnowledge } from '../../workspace/contextStore.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'

// Navigates the knowledge base root: open folders, make and remove folders,
// convert a folder into a volume, and share a volume (the Share dialog, for
// whoever may grant there). Double-clicking a volume opens it in a
// VolumeEditor. Each Volume has *Active in this workspace*, the Context
// view's checkbox for it (forge 16c), and its data class (forge 64f-2),
// which whoever may classify it changes in place. The root also lists the
// global Volumes every tenant reads, such as the Axiom Documentation (forge
// 170j-10): opened and left out of a workspace like any other, never changed.
function VolumesEditor({ registry, tabId }: EditorProps<VolumesObject>) {
  const [folders, setFolders] = useState<string[]>([])
  const [selected, setSelected] = useState<string>()
  const { volumes } = useVolumes()
  useWorkbenchSubject(
    tabId,
    { type: 'folder', id: `/${folders.join('/')}`, label: folders.at(-1) ?? 'Knowledge base', summary: 'A knowledge base folder' },
    { selection: selected ? { items: [volumes.find((v) => `global:${v.id}` === selected)?.name ?? selected] } : undefined },
  )
  const [newFolderOpen, setNewFolderOpen] = useState(false)
  const [sharing, setSharing] = useState<{ resource: string; name: string }>()
  const listing = useFolderListing(folders)
  const session = useSession()
  const can = useCan()
  const active = useActiveKnowledge()
  const volumeAt = (name: string) => volumes.find((v) => v.path === [...folders, name].join('/'))

  const navigate = (next: string[]) => {
    setFolders(next)
    setSelected(undefined)
    listing.clearError()
    box.onQuery('')
  }

  const everyones = folders.length === 0 ? volumes.filter((v) => v.global) : []
  const rows: { entry?: FolderEntry; everyone?: VolumeItem }[] = [...listing.folders.map((entry) => ({ entry })), ...everyones.map((everyone) => ({ everyone }))]
  const { shown, needed, box } = useListSearch(rows, ({ entry, everyone }) => (entry ? { id: entry.name, title: entry.name } : { id: `global:${everyone!.id}`, title: everyone!.name }))
  const selectedEntry = listing.folders.find((entry) => entry.name === selected)
  const selectedPath = selected ? { folders: [...folders, selected] } : undefined

  const makeFolder = (name: string) => {
    setNewFolderOpen(false)
    void listing.run(() => Volume.makeFolder({ path: { folders: [...folders, name] } }))
  }

  const removeFolder = () => {
    if (!selectedPath) return
    void listing.run(() => Volume.removeFolder({ path: selectedPath }))
  }

  const setClass = (name: string, value: DataClass) =>
    void listing.run(() => Volume.setClass({ path: { folders: [...folders, name] }, class: value }))
  const mayClassify = (name: string) => {
    const v = volumeAt(name)
    return !!v && can('volume.classify', `${tenantOf(session)}/volume:${v.id}`)
  }

  const createVolume = () => {
    if (!selectedPath) return
    void listing.run(async () => {
      const response = await Volume.createVolume({ path: selectedPath })
      log
        .In('kb')
        .Tags('volume')
        .With('volumeId', response.volumeId)
        .info('created volume %s', selectedPath.folders.join('/'))
    })
  }

  const activeIn = (id: string) => (
    <FormControlLabel
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      control={
        <Checkbox
          size="small"
          checked={active.checked(kindVolume, id)}
          disabled={!active.workspace}
          onChange={(_, on) => active.setChecked(kindVolume, id, on)}
        />
      }
      label={<Typography variant="caption">Active in this workspace</Typography>}
      slotProps={{ typography: { sx: { whiteSpace: 'nowrap' } } }}
    />
  )

  return (
    <Stack sx={{ height: '100%', minHeight: 0 }}>
      <Stack
        direction="row"
        sx={{ alignItems: 'center', gap: 1, px: 1, py: 0.5, borderBottom: 1, borderColor: 'divider' }}
      >
        <FolderBreadcrumbs
          rootLabel="Root"
          folders={folders}
          onNavigate={(depth) => navigate(folders.slice(0, depth))}
        />
        <ToolbarAction title="Refresh" onClick={listing.refresh}>
          <RefreshIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction title="New folder" onClick={() => setNewFolderOpen(true)}>
          <CreateNewFolderIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction
          title="Remove empty folder"
          disabled={!selectedEntry || selectedEntry.isVolume}
          onClick={removeFolder}
        >
          <DeleteIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction
          title="Convert to Library"
          disabled={!selectedEntry || selectedEntry.isVolume}
          onClick={createVolume}
        >
          <LibraryAddIcon fontSize="small" />
        </ToolbarAction>
        <ToolbarAction
          title="Share Library"
          disabled={!selectedEntry?.isVolume || !can('grant.read', `${tenantOf(session)}/kb`)}
          onClick={() =>
            void listing.run(async () => {
              if (!selectedPath || !selected) return
              const { volumeId } = await KnowledgeBase.openVolume({ path: selectedPath })
              if (volumeId) setSharing({ resource: `${tenantOf(session)}/volume:${volumeId}`, name: selected })
            })
          }
        >
          <ShareIcon fontSize="small" />
        </ToolbarAction>
      </Stack>

      {listing.error && (
        <Alert severity="error" onClose={listing.clearError} sx={{ m: 1 }}>
          {listing.error}
        </Alert>
      )}

      <Box sx={{ flexGrow: 1, overflow: 'auto' }}>
        {needed && <ListSearchBox {...box} label="Search this folder" sx={{ px: 2, pt: 1 }} />}
        {rows.length === 0 ? (
          <Typography color="text.secondary" sx={{ p: 2 }}>
            No folders
          </Typography>
        ) : (
          <List dense>
            {shown.map(({ entry, everyone }) => everyone ? (
              <ListItemButton
                key={`global:${everyone.id}`}
                selected={selected === `global:${everyone.id}`}
                onClick={() => setSelected(`global:${everyone.id}`)}
                onDoubleClick={() => void listing.run(() => openVolume(registry, everyone.path.split('/'), everyone.name))}
              >
                <ListItemIcon>
                  <PublicIcon color="primary" />
                </ListItemIcon>
                <ListItemText primary={everyone.name} secondary="Library for everyone, read only" />
                {activeIn(everyone.id)}
              </ListItemButton>
            ) : entry && (
              <ListItemButton
                key={entry.name}
                selected={entry.name === selected}
                onClick={() => setSelected(entry.name)}
                onDoubleClick={() =>
                  entry.isVolume
                    ? void listing.run(() => openVolume(registry, [...folders, entry.name]))
                    : navigate([...folders, entry.name])
                }
              >
                <ListItemIcon>
                  {entry.isVolume ? <LibraryBooksIcon color="primary" /> : <FolderIcon />}
                </ListItemIcon>
                <ListItemText
                  primary={entry.name}
                  secondary={entry.isVolume ? (entry.closed ? 'Library, closed to AI' : 'Library') : undefined}
                />
                {entry.isVolume && (
                  <Select
                    size="small"
                    variant="standard"
                    value={entry.class ?? 'internal'}
                    disabled={!mayClassify(entry.name)}
                    title="Data class: the model policy keeps it from the models its rule leaves out"
                    onClick={(e) => e.stopPropagation()}
                    onDoubleClick={(e) => e.stopPropagation()}
                    onChange={(e) => setClass(entry.name, e.target.value as DataClass)}
                    sx={{ mr: 2, minWidth: 110, typography: 'caption' }}
                  >
                    {dataClasses.map((c) => (
                      <MenuItem key={c.value} value={c.value} dense>
                        {c.label}
                      </MenuItem>
                    ))}
                  </Select>
                )}
                {entry.isVolume && volumeAt(entry.name) && activeIn(volumeAt(entry.name)!.id)}
              </ListItemButton>
              ),
            )}
          </List>
        )}
      </Box>

      {sharing && <ShareDialog resource={sharing.resource} title={sharing.name} onClose={() => setSharing(undefined)} />}

      <NameDialog
        open={newFolderOpen}
        title="New folder"
        onClose={() => setNewFolderOpen(false)}
        onCreate={makeFolder}
      />
    </Stack>
  )
}

export default VolumesEditor
