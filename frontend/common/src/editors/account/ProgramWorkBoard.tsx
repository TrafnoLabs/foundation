import { useState } from 'react'
import { Box, Button, FormControlLabel, MenuItem, Stack, Switch, TextField, Typography } from '@mui/material'
import type { ConnectedProgram, ProgramWork } from '../../services/Programs.ts'
import type { RecordData } from '../../services/Records.ts'
import { useQuery } from '../../live/useQuery.ts'
import { useSession } from '../../session/session.ts'

// The project in Tasks where a connected program shows its own work: the one
// thing it may write without the person saying yes each time. The projects
// offered are those of the tenant the person is in.
export function ProgramWorkBoard({ program, keep }: { program: ConnectedProgram; keep: (work: ProgramWork | null) => void }) {
  const { account } = useSession()
  const here = account?.tenantId ?? ''
  const { work } = program
  const elsewhere = !!work && work.tenantId !== here
  const [choosing, setChoosing] = useState(false)
  const list = useQuery<{ records: RecordData[] }>(choosing || (work && !elsewhere) ? 'records.find' : undefined, {
    entity: 'tasksProject', sort: [{ field: 'name' }], limit: 200,
  })
  const projects = (list.data?.records ?? []).filter((p) => !p.archived && !p.template && !p.deleting)
  const tenant = (id: string) => account?.tenants.find((t) => t.id === id)?.name ?? 'another tenant'
  const name = projects.find((p) => p._id === work?.project)?.name as string | undefined
  const set = (w: ProgramWork | null) => {
    setChoosing(false)
    keep(w)
  }
  return (
    <Box>
      <FormControlLabel
        control={
          <Switch
            size="small"
            checked={!!work || choosing}
            disabled={!program.changes && !work}
            onChange={(_, on) => (on ? setChoosing(true) : set(null))}
          />
        }
        label={<Typography variant="body2">Show its work in Tasks without asking me</Typography>}
      />
      <Typography variant="caption" color="text.secondary" component="p">
        {!program.changes
          ? 'It may only look. To let it, connect it again and let it change what you approve.'
          : elsewhere
            ? `It keeps a project in ${tenant(work.tenantId)} up to date. Everything else it changes still asks you first.`
            : work
              ? `It keeps ${name ? `“${name}”` : list.loading ? 'its project' : 'a project that is not there any more'} up to date. Everything else it changes still asks you first.`
              : 'It adds and updates its own tasks in one project you choose. Everything else it changes still asks you first.'}
      </Typography>
      {choosing && (
        <Stack direction="row" spacing={1} sx={{ mt: 1, alignItems: 'center' }}>
          <TextField
            select size="small" label={`Project in ${tenant(here)}`} value="" sx={{ flex: 1, minWidth: 0 }}
            disabled={list.loading || projects.length === 0}
            helperText={list.loading ? undefined : projects.length === 0 ? 'There is no project here. Make one in Tasks first.' : undefined}
            onChange={(e) => set({ tenantId: here, project: e.target.value })}
          >
            {projects.map((p) => <MenuItem key={p._id} value={p._id}>{String(p.name ?? '')}</MenuItem>)}
          </TextField>
          <Button size="small" onClick={() => setChoosing(false)}>Cancel</Button>
        </Stack>
      )}
      {work && !choosing && <Button size="small" onClick={() => setChoosing(true)}>Choose another project</Button>}
    </Box>
  )
}
