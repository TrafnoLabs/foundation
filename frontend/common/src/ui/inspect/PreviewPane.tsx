// How an app will be, beside how it is (forge 97c-2): one of its branches as
// a dry run, <app>/preview@<branch>, at the page the app is on. It reads the
// same records and writes nothing, whatever is pressed in it.

import { Suspense, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { Alert, Box, CircularProgress, Dialog, IconButton, Stack, Tooltip, Typography } from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import type { UiAction } from '../types.ts'
import { UiHostContext, type AppPreviewOf, type UiHost } from '../UiHostContext.ts'
import UiRenderer from '../UiRenderer.tsx'
import { UiSession, type UiSessionState } from '../UiSession.ts'

const closed: UiSessionState = { rev: 0, status: 'opening' }
const noop = () => () => {}

export interface PreviewPaneProps {
  shown: AppPreviewOf
  // The page the app itself is on, which the preview follows
  route?: string
  registry: EditorRegistry
  // Performs what changes nothing: a notice
  perform(session: UiSession, actions: UiAction[]): void
  compact: boolean
  onClose(): void
}

export default function PreviewPane({ shown, route, registry, perform, compact, onClose }: PreviewPaneProps) {
  const { app, branch } = shown
  const at = route || shown.route || ''
  const [session, setSession] = useState<UiSession>()
  // Something was pressed that would have changed something
  const [held, setHeld] = useState(false)
  const now = useRef({ perform, at })
  useEffect(() => {
    now.current = { perform, at }
  }, [perform, at])
  useEffect(() => {
    const s = new UiSession(`preview_${app}_${crypto.randomUUID()}`, `${app}/preview@${branch}`, now.current.at ? { route: now.current.at } : {}, compact ? { formFactor: 'phone' } : {})
    s.setActionHandler((actions) => {
      if (actions.some((a) => a.type === 'dryRun')) {
        setHeld(true)
        return // and not the handler's own Saved
      }
      now.current.perform(s, actions.filter((a) => a.type === 'toast'))
    })
    // Made in the effect, so a remount (React's strict mode) opens it again
    // oxlint-disable-next-line react/set-state-in-effect
    setSession(s)
    return () => {
      s.setActionHandler(undefined)
      s.close(true)
    }
  }, [app, branch, compact])
  const state = useSyncExternalStore(session?.subscribe ?? noop, session?.getState ?? (() => closed))

  // Where the app goes, it goes
  const went = useRef(at)
  useEffect(() => {
    if (!session || !at || went.current === at) return
    went.current = at
    session.emit([], { handler: 'app.navigate', payload: { route: at } })
  }, [session, at])

  const host: UiHost = useMemo(() => ({ others: [], setPresence: () => {}, registry, dry: true }), [registry])
  const page = (
    <Stack data-inspect="outside" role="region" aria-label="How it will be" sx={{ flex: 1, minWidth: 0, height: '100%', borderLeft: compact ? 0 : 2, borderColor: 'primary.main' }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', px: 1.5, py: 0.5, bgcolor: 'action.selected', borderBottom: 1, borderColor: 'divider' }}>
        <Typography variant="body2" sx={{ flex: 1, minWidth: 0 }}>
          <strong>How it will be.</strong> {held ? 'That was not saved: nothing you press here is.' : 'Try it: nothing you press here is saved.'}
        </Typography>
        <Tooltip title="Hide">
          <IconButton size="small" aria-label="Hide how it will be" onClick={onClose}>
            <CloseIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>
      {state.error && <Alert severity="error">{state.error.message}</Alert>}
      <Box sx={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        {session && state.tree ? (
          <UiHostContext.Provider value={host}>
            <Suspense fallback={<CircularProgress size={24} sx={{ m: 2 }} />}>
              <UiRenderer session={session} tree={state.tree} />
            </Suspense>
          </UiHostContext.Provider>
        ) : (
          !state.error && <CircularProgress size={24} sx={{ m: 2 }} />
        )}
      </Box>
    </Stack>
  )
  // On a phone there is no room beside
  return compact ? (
    <Dialog fullScreen open onClose={onClose}>
      {page}
    </Dialog>
  ) : (
    page
  )
}
