import { FormControlLabel, Link, Stack, Switch, Typography } from '@mui/material'
import { contextViewId } from '../chronicle/chatFocus.ts'
import { openSideView } from '../workbench/sideView.ts'
import { useWorkspace } from '../workspace/workspaceStore.ts'
import type { ContextControlProps } from '../editors/chat/points.ts'
import { useQuery } from '../live/index.ts'
import type { ConnectionList } from '../services/Connectors.ts'
import { useCan } from '../session/permissions.ts'
import { useSetting } from '../settings/configStore.ts'
import { SearchDials, type SearchDialsValue } from './SearchDials.tsx'

// Whether a message may take pages from the web (forge 67c): the tenant has a
// search provider, this chat mode may search and so may the person. The
// server decides again at each search.
function useMaySearchWeb(mode: string | undefined): boolean {
  const modes = useSetting<string[]>('web.search', 'modes', 'user') ?? []
  const allowed = useCan()('web.search')
  const { data } = useQuery<ConnectionList>('connections.list', { contract: 'web.search@1' })
  return allowed && !!mode && modes.includes(mode) && !!data?.connections.some((c) => c.status === 'ok')
}

// RAG Search: whether retrieval runs for the conversation, the preset chips,
// the two dials (documentation/ContextRetrieval.md) and Top-K, the
// most segments injected. The server's "rag" context provider reads them.
function RagControl({ value, onChange, mode }: ContextControlProps) {
  const workspace = useWorkspace().current
  const web = useMaySearchWeb(mode)
  const enabled = value.enabled !== false
  const sources = (value.sources ?? {}) as Record<string, boolean>

  return (
    <Stack spacing={1}>
      <FormControlLabel
        control={<Switch size="small" checked={enabled} onChange={(_, on) => onChange({ ...value, enabled: on })} />}
        label="Search Libraries and Chronicles"
      />
      <SearchDials value={value as SearchDialsValue} onChange={(v) => onChange({ ...v })} disabled={!enabled} web={web} />
      <Typography variant="caption" color="text.secondary">
        Libraries and memory: from the workspace{workspace ? ` “${workspace.name}”` : ''}.{' '}
        <Link component="button" variant="caption" onClick={() => openSideView(contextViewId)} sx={{ verticalAlign: 'baseline' }}>
          Choose them in the Context view
        </Link>
      </Typography>
      {web && sources.web && (
        <Typography variant="caption" color="text.secondary">
          The words of each message go to the tenant’s search provider.
        </Typography>
      )}
      <Typography variant="caption" color="text.secondary">
        The best-matching passages and memory entries go with each message, numbered, so the reply can cite them.
      </Typography>
    </Stack>
  )
}

export default RagControl
