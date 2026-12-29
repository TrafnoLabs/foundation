// Under Settings › AI › Embedding model: the model search uses, how much is
// embedded with it, and *Reindex everything* (forge 099-073).

import { useCallback, useEffect, useState } from 'react'
import { Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, Stack, Typography } from '@mui/material'
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutlineOutlined'
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutlineOutlined'
import { log } from '../../logging/index.ts'
import { Index, type PartStatus, type StatusResponse } from '../../services/Index.ts'
import { useConfig } from '../../settings/configStore.ts'

const indexLog = log.In('index')

const titles: Record<PartStatus['id'], string> = { volumes: 'Libraries', chronicles: 'Chronicles', records: "Apps' records" }

const RUNNING = 2_000
const IDLE = 20_000

function messageOf(err: unknown) {
  return err instanceof Error ? err.message : String(err)
}

function EmbeddingStatus() {
  const [status, setStatus] = useState<StatusResponse>()
  const [failure, setFailure] = useState<string>()
  const [asking, setAsking] = useState(false)
  // Asked again at once when the setting is saved or a reindex is started
  const revision = useConfig('ai.embedding', 'app').view?.revision
  const [started, setStarted] = useState(0)

  useEffect(() => {
    let stopped = false
    let timer: ReturnType<typeof setTimeout>
    const read = async () => {
      let next = IDLE
      try {
        const s = await Index.status()
        if (stopped) return
        setStatus(s)
        setFailure(undefined)
        if (s.parts.some((p) => p.running)) next = RUNNING
      } catch (err) {
        if (stopped) return
        setFailure(messageOf(err))
      }
      timer = setTimeout(() => void read(), next)
    }
    void read()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [revision, started])

  const reindex = useCallback(async () => {
    setAsking(false)
    try {
      await Index.reindex({ force: true })
      setStarted((n) => n + 1)
    } catch (err) {
      indexLog.fromError(err).warn('cannot reindex everything')
      setFailure(messageOf(err))
    }
  }, [])

  const running = status?.parts.some((p) => p.running) ?? false
  return (
    <Stack spacing={1} sx={{ mt: 2 }}>
      {failure && <Alert severity="error">{failure}</Alert>}
      {status && (
        <>
          <Typography variant="body2">
            In use: <strong>{status.model}</strong>, {status.dimensions} dimensions
          </Typography>
          {status.parts.map((p) => (
            <PartRow key={p.id} part={p} />
          ))}
          {running && (
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              Search keeps answering meanwhile: by keywords, and by meaning for what is embedded already.
            </Typography>
          )}
        </>
      )}
      <Button size="small" variant="outlined" sx={{ alignSelf: 'flex-start' }} disabled={!status || running} onClick={() => setAsking(true)}>
        Reindex everything
      </Button>
      <Dialog open={asking} onClose={() => setAsking(false)}>
        <DialogTitle>Reindex everything?</DialogTitle>
        <DialogContent>
          <DialogContentText>
            Every Library, Chronicle entry and searchable record of every tenant is embedded again with {status?.model}, which your AI provider charges for. Switching the
            model already does this by itself; you need it only when the results look wrong, or when what answers under the model's name has changed.
          </DialogContentText>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAsking(false)}>Cancel</Button>
          <Button variant="contained" onClick={() => void reindex()}>
            Reindex everything
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  )
}

function PartRow({ part }: { part: PartStatus }) {
  let state = 'Up to date'
  if (part.running) state = part.waiting > 0 ? `Indexing, ${part.waiting} ${part.waiting === 1 ? 'file' : 'files'} left` : 'Indexing'
  else if (part.problem) state = part.problem
  return (
    <Stack direction="row" spacing={1} sx={{ alignItems: 'flex-start' }}>
      {part.running ? (
        <CircularProgress size={16} sx={{ mt: 0.25, flexShrink: 0 }} />
      ) : part.problem ? (
        <ErrorOutlineIcon color="warning" sx={{ fontSize: 18, mt: 0.125 }} />
      ) : (
        <CheckCircleOutlineIcon color="success" sx={{ fontSize: 18, mt: 0.125 }} />
      )}
      <Typography variant="body2" sx={{ width: 110, flexShrink: 0 }}>
        {titles[part.id] ?? part.id}
      </Typography>
      <Typography variant="body2" sx={{ color: 'text.secondary', minWidth: 0, overflowWrap: 'anywhere' }}>
        {state}
      </Typography>
    </Stack>
  )
}

export default EmbeddingStatus
