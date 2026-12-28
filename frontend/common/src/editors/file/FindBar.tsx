import { useEffect, useRef, useState } from 'react'
import { InputBase, Paper, Typography } from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import KeyboardArrowDownIcon from '@mui/icons-material/KeyboardArrowDown'
import KeyboardArrowUpIcon from '@mui/icons-material/KeyboardArrowUp'
import ToolbarAction from '../../components/folders/ToolbarAction.tsx'
import { log } from '../../logging/index.ts'
import { Volume, type Mark } from '../../services/Volume.ts'

export interface Found {
  places: Mark[][]
  at: number // the one shown, from 0
  more: boolean
}

// Looks for words in the whole file, which the server has read
function FindBar({ path, focus, page, found, onFound, onClose }: {
  path: readonly string[]
  focus: number // takes the keyboard each time it changes
  page: () => number // the page being read, from which the first is chosen
  found?: Found
  onFound: (found?: Found) => void
  onClose: () => void
}) {
  const [query, setQuery] = useState('')
  const field = useRef<HTMLInputElement>(null)
  const latest = useRef({ page, onFound })
  useEffect(() => {
    latest.current = { page, onFound }
  })
  useEffect(() => field.current?.select(), [focus])
  const q = query.trim()
  useEffect(() => {
    if (!q) {
      latest.current.onFound(undefined)
      return
    }
    const abort = new AbortController()
    const timer = setTimeout(() => {
      Volume.findInPages(path, q, abort.signal)
        .then(({ found: places, more }) => {
          const here = latest.current.page()
          latest.current.onFound({ places, more, at: Math.max(0, places.findIndex((p) => p[0]?.page >= here)) })
        })
        .catch((err: unknown) => {
          if (!abort.signal.aborted) log.In('kb').fromError(err).warn('cannot look in the file')
        })
    }, 250)
    return () => {
      clearTimeout(timer)
      abort.abort()
    }
  }, [path, q])
  const count = found?.places.length ?? 0
  const step = (by: number) => found && count && onFound({ ...found, at: (found.at + by + count) % count })
  return (
    <Paper
      elevation={3}
      role="search"
      sx={{ position: 'absolute', top: 8, right: 16, zIndex: 1, display: 'flex', alignItems: 'center', pl: 1.5, maxWidth: 'calc(100% - 32px)' }}
      onKeyDown={(e) => {
        if (e.key === 'Escape') onClose()
        else if (e.key === 'Enter' && e.target === field.current) step(e.shiftKey ? -1 : 1)
      }}
    >
      <InputBase inputRef={field} autoFocus value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Find in this file" inputProps={{ 'aria-label': 'Find in this file', maxLength: 200 }} sx={{ fontSize: 14, minWidth: 0 }} />
      <Typography variant="caption" color="text.secondary" role="status" sx={{ px: 1, whiteSpace: 'nowrap' }}>
        {!q || !found ? '' : count ? `${found.at + 1} of ${count}${found.more ? '+' : ''}` : 'Not found'}
      </Typography>
      <ToolbarAction title="Previous" disabled={!count} onClick={() => step(-1)}><KeyboardArrowUpIcon fontSize="small" /></ToolbarAction>
      <ToolbarAction title="Next" disabled={!count} onClick={() => step(1)}><KeyboardArrowDownIcon fontSize="small" /></ToolbarAction>
      <ToolbarAction title="Close" onClick={onClose}><CloseIcon fontSize="small" /></ToolbarAction>
    </Paper>
  )
}

export default FindBar
