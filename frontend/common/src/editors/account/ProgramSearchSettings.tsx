import { useEffect, useRef, useState } from 'react'
import { Alert, Box, Button, Collapse, FormControlLabel, Stack, Switch, Typography } from '@mui/material'
import ExpandLess from '@mui/icons-material/ExpandLess'
import ExpandMore from '@mui/icons-material/ExpandMore'
import { SearchDials, type SearchDialsValue } from '../../retrieval/SearchDials.tsx'
import { Programs, type ConnectedProgram, type ProgramSearch } from '../../services/Programs.ts'
import { useConfig } from '../../settings/configStore.ts'

const most = 20

// How a connected program searches (forge 77g-5): as the person's chat, or
// by dials of its own, kept as they are moved.
export function ProgramSearchSettings({ program, onChanged }: { program: ConnectedProgram; onChanged: (search: ProgramSearch | null) => void }) {
  const chat = useConfig('chat.context.defaults.rag').view?.value as SearchDialsValue | undefined
  const [open, setOpen] = useState(false)
  const [error, setError] = useState<string>()
  const waiting = useRef<{ timer: number; save: () => void }>(undefined)
  useEffect(() => () => {
    if (waiting.current) { // closed before the last move was kept
      window.clearTimeout(waiting.current.timer)
      waiting.current.save()
    }
  }, [])

  const keep = (search: ProgramSearch | null, now: boolean) => {
    onChanged(search)
    window.clearTimeout(waiting.current?.timer)
    const save = () => {
      waiting.current = undefined
      Programs.search({ id: program.id, search }).then(() => setError(undefined), (err: Error) => setError(err.message))
    }
    if (now) save()
    else waiting.current = { save, timer: window.setTimeout(save, 400) }
  }
  const asChat: ProgramSearch = {
    preset: chat?.preset ?? '',
    lexicalSemantic: chat?.lexicalSemantic ?? 0,
    chronicleLibrary: chat?.chronicleLibrary ?? 0,
    topK: Math.max(1, Math.min(chat?.topK || 8, most)),
    // The web is chat's alone
    sources: { library: chat?.sources?.library ?? true, chronicle: chat?.sources?.chronicle ?? true, records: chat?.sources?.records ?? false },
  }
  const id = `search-settings-${program.id}`
  return (
    <Box>
      <Button size="small" onClick={() => setOpen(!open)} aria-expanded={open} aria-controls={id} endIcon={open ? <ExpandLess /> : <ExpandMore />}>
        Search settings: {program.search ? 'its own' : 'same as my chat'}
      </Button>
      <Collapse in={open} id={id} unmountOnExit>
        <Stack spacing={1} sx={{ pt: 1, px: 1 }}>
          <FormControlLabel
            control={<Switch size="small" checked={!program.search} onChange={(_, same) => keep(same ? null : asChat, true)} />}
            label="Same as my chat"
          />
          <SearchDials value={program.search ?? asChat} onChange={(v) => keep(v, false)} disabled={!program.search} most={most} />
          <Typography variant="caption" color="text.secondary">
            Used when {program.name} does not say how to search. It always looks in Axiom’s guides too.
          </Typography>
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </Collapse>
    </Box>
  )
}
