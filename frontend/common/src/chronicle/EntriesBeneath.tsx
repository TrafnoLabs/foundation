import { useEffect, useMemo, useState } from 'react'
import { Alert, Box, Button, CircularProgress, Collapse, IconButton, Stack, Tooltip, Typography } from '@mui/material'
import ChevronRightIcon from '@mui/icons-material/ChevronRight'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import MarkdownText from '../components/markdown/MarkdownText.tsx'
import { log } from '../logging/index.ts'
import ListSearchBox from '../search/ListSearchBox.tsx'
import { useListSearch } from '../search/useListSearch.ts'
import { Chronicle, type Entry, type EntryType } from '../services/Chronicle.ts'
import { beneath, withParents } from './beneath.ts'
import { typeOf } from './chronicleStore.ts'

const chronicleLog = log.In('chronicle')

// What an entry says, read when it is opened and again when it changed
function EntryText({ entry }: { entry: Entry }) {
  const [text, setText] = useState<string>()
  const [failed, setFailed] = useState<string>()
  useEffect(() => {
    let gone = false
    Chronicle.get(entry.id).then(
      (r) => {
        if (gone) return
        setFailed(undefined)
        setText(r.entry?.fullSummary || r.entry?.fullContext || '')
      },
      (err: unknown) => {
        chronicleLog.fromError(err).With('entryId', entry.id).warn('cannot read the entry')
        if (!gone) setFailed(err instanceof Error ? err.message : String(err))
      },
    )
    return () => {
      gone = true
    }
  }, [entry.id, entry.updated])
  if (failed) return <Alert severity="warning">{failed}</Alert>
  if (text === undefined) return <CircularProgress size={16} />
  if (!text) return <Typography variant="body2" color="text.secondary">It has only its short summary.</Typography>
  return <MarkdownText text={text} />
}

interface RowProps {
  entry: Entry
  depth: number
  tree: Map<string, Entry[]>
  shown?: Set<string> // what the search keeps; every entry without it
  types: readonly EntryType[]
  onOpen: (entry: Entry) => void
}

function Row({ entry, depth, tree, shown, types, onOpen }: RowProps) {
  const [reading, setReading] = useState(false)
  const [closed, setClosed] = useState(false)
  const kids = (tree.get(entry.id) ?? []).filter((e) => !shown || shown.has(e.id))
  const unfolded = !closed || !!shown
  return (
    <Box component="li" sx={{ listStyle: 'none' }}>
      <Stack direction="row" sx={{ alignItems: 'flex-start', pl: depth * 2.5, pr: 0.5, py: 0.25, borderRadius: 1, '&:hover': { bgcolor: 'action.hover' } }}>
        <IconButton size="small" sx={{ p: 0.25, visibility: kids.length ? 'visible' : 'hidden' }} disabled={!!shown} onClick={() => setClosed((c) => !c)}
          aria-label={`${unfolded ? 'Collapse' : 'Expand'} ${entry.title}`} aria-expanded={unfolded}
        >
          {unfolded ? <ExpandMoreIcon fontSize="small" /> : <ChevronRightIcon fontSize="small" />}
        </IconButton>
        <Box component="button" type="button" onClick={() => setReading((r) => !r)} aria-expanded={reading}
          sx={{ flex: 1, minWidth: 0, textAlign: 'left', border: 0, bgcolor: 'transparent', color: 'text.primary', cursor: 'pointer', px: 0.5, py: 0.25, font: 'inherit' }}
        >
          <Typography variant="body2" sx={{ fontWeight: 600, overflowWrap: 'anywhere' }}>
            {typeOf(types, entry.type)?.icon} {entry.title}
          </Typography>
          {entry.shortSummary && (
            <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
              {entry.shortSummary}
            </Typography>
          )}
        </Box>
        <Tooltip title="Open it to change it">
          <IconButton size="small" aria-label={`Open ${entry.title}`} onClick={() => onOpen(entry)}>
            <OpenInNewIcon sx={{ fontSize: 16 }} />
          </IconButton>
        </Tooltip>
      </Stack>
      <Collapse in={reading} unmountOnExit>
        <Box sx={{ ml: depth * 2.5 + 4, mr: 1, mb: 1, pl: 1.5, borderLeft: 2, borderColor: 'divider' }}>
          <EntryText entry={entry} />
        </Box>
      </Collapse>
      {unfolded && kids.length > 0 && (
        <Box component="ul" sx={{ m: 0, p: 0 }}>
          {kids.map((k) => <Row key={k.id} entry={k} depth={depth + 1} tree={tree} shown={shown} types={types} onOpen={onOpen} />)}
        </Box>
      )}
    </Box>
  )
}

// The entries beneath one, as a tree to read (forge 099-181): each with its
// short summary, and what it says shown in place by a click. It scrolls by
// itself, so that the entry's own fields stay near however many there are.
function EntriesBeneath({ root, entries, types, onOpen, onNew }: {
  root: string
  entries: readonly Entry[]
  types: readonly EntryType[]
  onOpen: (entry: Entry) => void
  onNew?: () => void // absent where the person may not add one
}) {
  const tree = useMemo(() => beneath(entries, root), [entries, root])
  const all = useMemo(() => [...tree.values()].flat(), [tree])
  const search = useListSearch(all, (e) => ({ id: e.id, title: e.title, text: e.shortSummary }))
  if (all.length === 0) return null
  const shown = search.searching ? withParents(tree, new Set(search.shown.map((e) => e.id))) : undefined
  return (
    <Stack spacing={1} component="section" aria-label="Entries beneath this one">
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        <Typography variant="subtitle2" sx={{ flex: 1 }}>
          Beneath it ({all.length})
        </Typography>
        {onNew && <Button size="small" onClick={onNew}>New entry here</Button>}
      </Stack>
      {search.needed && <ListSearchBox {...search.box} label="Search the entries beneath" />}
      <Box component="ul" sx={{ m: 0, p: 0.5, maxHeight: '60vh', overflow: 'auto', border: 1, borderColor: 'divider', borderRadius: 1 }}>
        {(tree.get(root) ?? []).filter((e) => !shown || shown.has(e.id)).map((e) => (
          <Row key={e.id} entry={e} depth={0} tree={tree} shown={shown} types={types} onOpen={onOpen} />
        ))}
      </Box>
    </Stack>
  )
}

export default EntriesBeneath
