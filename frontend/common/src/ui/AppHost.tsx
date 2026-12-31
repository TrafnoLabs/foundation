// The editor of every app editor kind (documentation/ServerUI.md › App
// editor kinds; documentation/Apps.md › Built in slice 34): it opens the
// kind's page as a UI session, renders its tree, shows who else has the
// same object open, reports the page's subject to the workbench, follows
// the page's title in the tab's name and performs the client actions
// handlers return. An app's main tab is drawn in its frame, which shows
// the title and presence, so it has no header of its own.

import { Alert, Box, Button, Chip, CircularProgress, Snackbar, Stack, Typography } from '@mui/material'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { safeHref } from '../components/markdown/links.ts'
import { live } from '../live/LiveConnection.ts'
import { PresenceAvatars } from '../live/PresenceAvatars.tsx'
import { usePresence, type PresentUser } from '../live/usePresence.ts'
import { LiveTenant, useQuery } from '../live/useQuery.ts'
import Drawn from '../logging/Drawn.tsx'
import { log } from '../logging/index.ts'
import { useCopyOf } from '../copyto/copyTo.ts'
import { useCan } from '../session/permissions.ts'
import { useSession } from '../session/session.ts'
import { useContributions } from '../workbench/extensions/index.ts'
import type { EditorProps } from '../workbench/points.ts'
import { useWorkbenchSubject } from '../workbench/context/WorkbenchContext.ts'
import { openWorkbenchLink } from '../workbench/links.ts'
import { AppEditorObject, parseKind } from './AppEditorObject.ts'
import StandingNotice from '../editors/tenants/StandingNotice.tsx'
import { mayOpenApp, onNavigateRequest, openAppAt, useInstalledApps } from './editorKinds.ts'
import { fieldKey, focusField } from './focusField.ts'
import { Beside, PointingBar, usePointing } from './inspect/ChangeApp.tsx'
import PreviewPane from './inspect/PreviewPane.tsx'
import { inspectors, type PointedThing } from './points.ts'
import { AppMenu } from './renderers/apps/AppMenu.tsx'
import type { UiAction, UiNode } from './types.ts'
import { UiHostContext, type AppPreviewOf, type UiHost } from './UiHostContext.ts'
import UiRenderer from './UiRenderer.tsx'

// The Share dialog a page's Share button opens on one record (forge 07j)
const ShareDialog = lazy(() => import('../components/share/ShareDialog.tsx'))
import { useSeen } from './useSeen.ts'
import { UiSession, type UiSessionState } from './UiSession.ts'
import type { FormFactor } from './formFactorRule.ts'

const logger = log.In('ui').Tags('host')

// Open sessions by id: a remount (StrictMode, a moved tab) keeps the
// session; it closes once nothing holds it, a moment after its last unmount
const open = new Map<string, { session: UiSession; holders: number; closing?: ReturnType<typeof setTimeout> }>()

function acquire(id: string, page: string, params: unknown, formFactor?: FormFactor, tenant?: string): UiSession {
  let entry = open.get(id)
  if (!entry || entry.session.page !== page) {
    const session = new UiSession(id, page, params, { formFactor, tenant })
    entry = { session, holders: 0 }
    open.set(id, entry)
  }
  return entry.session
}

function hold(session: UiSession) {
  const entry = open.get(session.id)
  if (!entry || entry.session !== session) return
  clearTimeout(entry.closing)
  entry.holders++
}

function release(session: UiSession, forget: () => boolean) {
  const entry = open.get(session.id)
  if (!entry || entry.session !== session) return
  entry.holders--
  if (entry.holders > 0) return
  entry.closing = setTimeout(() => {
    open.delete(session.id)
    session.close(forget())
  }, 0)
}

// Whether a presence.avatars node in the tree joins object: the page is
// present there itself, and the tab must not join it a second time
function joins(node: UiNode | undefined, object: string): boolean {
  if (!node) return false
  if (node.type === 'presence.avatars' && node.props?.join === object) return true
  return (node.children ?? []).some((c) => joins(c, object)) || Object.values(node.slots ?? {}).some((list) => list.some((c) => joins(c, object)))
}

export interface AppHostProps extends EditorProps<AppEditorObject> {
  page: string // "<appId>/<page>"
  // The form factor the page is drawn for, when not the window's: Forge's
  // phone preview (forge 87a-4)
  formFactor?: FormFactor
}

function AppHost({ object, registry, tabId, page, formFactor }: AppHostProps) {
  // A toast, with an action button (Undo) that runs a handler while it is
  // shown (forge 07o); key makes a new toast restart its timer
  const [toast, setToast] = useState<{
    message: string
    severity: 'success' | 'info' | 'warning' | 'error'
    label?: string
    handler?: string
    payload?: Record<string, unknown>
    duration?: number
    session?: UiSession
    key: number
  }>()
  const [share, setShare] = useState<{ resource: string; title?: string }>()

  const perform = useCallback(
    (s: UiSession, actions: UiAction[]) => {
      for (const a of actions) {
        switch (a.type) {
          case 'toast':
            setToast({ message: a.message ?? '', severity: a.severity ?? 'info', label: a.label, handler: a.handler, payload: a.payload, duration: a.duration, session: s, key: Date.now() })
            break
          case 'openEditor':
            if (a.kind && a.id) registry.edit(new AppEditorObject({ kind: a.kind, id: a.id, name: a.name, helpText: a.helpText, params: a.params, tenant: object.tenant }))
            break
          case 'openLink':
            // A web link in a new browser tab (forge 26j-3e; http: too since
            // forge 63l-3), or a path of this site (forge 66g-4), else a workbench: link, through the subject openers (forge 15b)
            if (a.url && (/^https?:\/\//.test(a.url) || /^\/(?![/\\])/.test(a.url))) window.open(a.url, '_blank', 'noopener,noreferrer')
            // A number or an address goes to the person's phone or mail program and leaves this page as it is (forge 099-124)
            else if (a.url && /^(tel|mailto):/i.test(a.url) && safeHref(a.url)) window.location.assign(a.url)
            else if (a.url)
              void openWorkbenchLink(registry, a.url).then((opened) => {
                if (!opened) setToast({ message: `Nothing here opens ${a.url}`, severity: 'warning', key: Date.now() })
              })
            break
          case 'rename':
            if (a.name) registry.rename(tabId, a.name)
            break
          case 'close':
            // Not an app's main tab, which is the app itself
            if (parseKind(object.kind).kind !== 'main') registry.close(tabId)
            break
          case 'navigate':
            // From a page outside the app's main tab (or another app's panel in
            // it, which names its app): open the app there
            if (a.page) openAppAt(registry, a.app || parseKind(object.kind).app || page.split('/')[0], a.page)
            break
          case 'copy':
            // a browser may refuse (no permission, the page not focused): say so in the log, never as a page error
            navigator.clipboard?.writeText(a.text ?? '').catch((err: unknown) => logger.fromError(err).warn('the browser refused to copy'))
            break
          case 'download': {
            // A data: or https: URL, else the text as a file
            const blob = a.url ? undefined : URL.createObjectURL(new Blob([a.text ?? ''], { type: 'text/plain' }))
            const link = document.createElement('a')
            link.href = a.url || blob || ''
            link.download = a.fileName ?? ''
            link.click()
            if (blob) setTimeout(() => URL.revokeObjectURL(blob), 1000)
            break
          }
          case 'focus':
            if (a.kind && a.id && a.name) focusField(fieldKey(a.kind, a.id, a.name), undefined, a.text || undefined)
            break
          case 'share':
            if (a.resource) setShare({ resource: a.resource, title: a.name || undefined })
            break
          case 'confirm':
            if (a.handler) s.emit([], { handler: a.handler, payload: { confirmed: window.confirm(a.message ?? 'Are you sure?') } })
            break
          default:
            logger.With('action', a.type).warn('the %s action is not supported yet', a.type)
        }
      }
    },
    [registry, tabId, object.kind, page],
  )

  // One session per tab, resumed by its id after a reload
  const id = (object.session || tabId).replace(/[^A-Za-z0-9_-]/g, '_')
  const session = acquire(id, page, object.params, formFactor, object.tenant)
  useEffect(() => {
    session.setActionHandler((actions) => perform(session, actions))
    return () => session.setActionHandler(undefined)
  }, [session, perform])
  useEffect(() => {
    hold(session)
    // The tab is gone, rather than moved, when the layout no longer has it
    return () => release(session, () => !registry.isOpen(tabId))
  }, [session, registry, tabId])

  const state: UiSessionState = useSyncExternalStore(session.subscribe, session.getState)
  const status = useSyncExternalStore((l) => live.onStatus(l), () => live.getStatus())
  const compact = useSyncExternalStore(session.subscribeFormFactor, session.getFormFactor) === 'phone'

  // An app's main tab goes to the routes deep links and other tabs ask for.
  // A tab of another kind (Forge's draft run) names its app by its page
  const parsed = parseKind(object.kind)
  const app = parsed.app || page.split('/')[0]
  const kind = parsed.app ? parsed.kind : page.split('/')[1]
  useEffect(() => {
    if (kind !== 'main') return
    return onNavigateRequest(tabId, (route) => session.emit([], { handler: 'app.navigate', payload: { route } }))
  }, [kind, tabId, session])
  // The tab is named by its page's title (an app's main tab, its name)
  useEffect(() => {
    if (state.title && state.title !== object.name) registry.rename(tabId, state.title)
  }, [state.title, object.name, registry, tabId])
  // An app uninstalled, or a page an upgrade removed: the tab closes
  useEffect(() => {
    if (state.error?.errorCode === 'app_page_gone') registry.close(tabId)
  }, [state.error, registry, tabId])

  // Presence in the page's subject (its record), else the tab's object,
  // with what this window has selected; when the page joins it itself (a
  // presence bar), the tab only shows who is there
  const subjectObject = state.subject?.object ?? `app_${app}_${kind}.${object.id.replace(/[^A-Za-z0-9_-]/g, '_')}`
  const joined = useMemo(() => joins(state.tree, subjectObject), [state.tree, subjectObject])
  const [presenceState, setPresenceState] = useState<Record<string, unknown>>({})
  // What this window has selected is told either way: the page's own list of
  // who is there joins with none (forge 50c-2)
  const presence = usePresence(joined && Object.keys(presenceState).length === 0 ? undefined : subjectObject, presenceState)
  const { data: present } = useQuery<PresentUser[]>(joined ? 'live.presence' : undefined, { object: subjectObject })
  const others = useMemo(() => (joined ? (present ?? []).filter((u) => u.connection !== presence.me) : presence.others), [joined, present, presence.me, presence.others])
  // What mui.corner holds is drawn here, so it stays put while the page scrolls
  const [corner, setCorner] = useState<HTMLElement | null>(null)

  // Change this app (forge 97c-1), for those the server lets ask where its
  // things came from, while there is something to lead them to
  const [inspector] = useContributions(inspectors)
  const apps = useInstalledApps()
  const can = useCan()
  const tenantId = useSession().account?.tenantId
  const may = !!state.mayInspect && !!inspector && !object.tenant && (!inspector.app || mayOpenApp(inspector.app, { can, tenantId }))
  const changingOn = !!state.inspecting
  const [area, setArea] = useState<HTMLElement | null>(null)
  useSeen(session, area)
  const [pointed, setPointed] = useState<PointedThing>()
  // Your changes in place of a thing, and how the app will be beside how it
  // is (forge 97c-2)
  const [listing, setListing] = useState(false)
  const [preview, setPreview] = useState<AppPreviewOf>()
  const change = useCallback(
    (on: boolean) => {
      setListing(false)
      if (!on) setPointed(undefined)
      session.inspect(on)
    },
    [session],
  )
  const changing = useMemo(() => (may ? { on: changingOn, set: change, list: () => setListing(true) } : undefined), [may, changingOn, change])
  usePointing(
    session,
    changingOn,
    area,
    (thing) => {
      setListing(false)
      setPointed((old) => ({ ...thing, n: (old?.n ?? 0) + 1 }))
    },
    () => change(false),
  )

  const copyable = object.tenant ? undefined : state.subject?.object
  const copyOf = useCopyOf(copyable)
  const copies = useRef(copyOf)
  useEffect(() => {
    copies.current = copyOf
  })
  const mayCopy = !!copyOf

  const host: UiHost = useMemo(
    () => ({ others, registry, corner, changing, copy: mayCopy ? () => copies.current?.() : undefined, preview: setPreview, tenant: object.tenant, setPresence: (s) => setPresenceState((old) => (JSON.stringify({ ...old, ...s }) === JSON.stringify(old) ? old : { ...old, ...s })) }),
    [others, registry, corner, changing, mayCopy, object.tenant],
  )
  useWorkbenchSubject(tabId, state.subject)
  const beside = may && inspector && (listing || (changingOn && pointed)) ? inspector : undefined
  const leaveBeside = () => {
    setListing(false)
    setPointed(undefined)
    setPreview(undefined)
  }

  return (
    <UiHostContext.Provider value={host}>
      <Stack sx={{ height: '100%', position: 'relative' }}>
        {state.framed ? (
          status !== 'open' && <Chip size="small" color="warning" label={status === 'connecting' ? 'Reconnecting…' : 'Offline'} sx={{ alignSelf: 'flex-end', m: 0.5 }} />
        ) : (
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', px: 1, py: 0.5, borderBottom: 1, borderColor: 'divider', minHeight: 36 }}>
            <Typography variant="subtitle2" sx={{ flex: 1 }} noWrap>
              {state.title ?? object.name}
            </Typography>
            {status !== 'open' && <Chip size="small" color="warning" label={status === 'connecting' ? 'Reconnecting…' : 'Offline'} />}
            <PresenceAvatars users={others} />
            <AppMenu />
          </Stack>
        )}
        {changingOn && <PointingBar onDone={() => change(false)} />}
        {!object.tenant && <StandingNotice app={app} />}
        {state.error && (
          <Alert severity="error" onClose={() => session.clearError()} sx={{ m: 1 }}>
            {state.error.message}
          </Alert>
        )}
        <Stack direction="row" sx={{ flex: 1, minHeight: 0 }}>
          <Box ref={setArea} sx={{ flex: 1, minWidth: 0, overflow: 'auto' }}>
            {state.tree ? (
              <Suspense fallback={<CircularProgress size={24} sx={{ m: 2 }} />}>
                {/* a tab of another tenant's page (a global space's) reads that tenant in its renderers' own queries too */}
                <LiveTenant.Provider value={object.tenant}>
                  <UiRenderer key={session.id} session={session} tree={state.tree} />
                  <Drawn id={tabId} app={app} />
                </LiveTenant.Provider>
              </Suspense>
            ) : state.status === 'opening' ? (
              <Box sx={{ display: 'flex', justifyContent: 'center', p: 2 }}>
                <CircularProgress size={24} />
              </Box>
            ) : null}
          </Box>
          {beside && preview && <PreviewPane key={`${preview.app}@${preview.branch}`} shown={preview} route={state.subject?.route} registry={registry} perform={perform} compact={compact} onClose={() => setPreview(undefined)} />}
          {beside && (
            <Beside compact={compact} narrow={!!preview} onClose={leaveBeside}>
              <Suspense fallback={<CircularProgress size={24} sx={{ m: 2 }} />}>
                <beside.component app={app} name={apps.apps.find((a) => a.id === app)?.title ?? ""} pointed={listing ? undefined : pointed} registry={registry} perform={perform} onClose={leaveBeside} />
              </Suspense>
            </Beside>
          )}
        </Stack>
        {/* above a phone's tabs, which a framed app has at the bottom; only what is in it takes presses */}
        <Box
          ref={setCorner}
          sx={{ position: 'absolute', right: 16, bottom: compact && state.framed ? 72 : 16, zIndex: (theme) => theme.zIndex.fab, maxWidth: 'calc(100% - 32px)', pointerEvents: 'none', '& > *': { pointerEvents: 'auto' } }}
        />
      </Stack>
      {share && (
        <Suspense fallback={null}>
          <ShareDialog resource={share.resource} title={share.title} onClose={() => setShare(undefined)} />
        </Suspense>
      )}
      <Snackbar
        key={toast?.key}
        open={!!toast}
        autoHideDuration={toast?.duration ?? (toast?.label ? 6000 : 4000)}
        onClose={(_, reason) => reason !== 'clickaway' && setToast(undefined)}
      >
        <Alert
          severity={toast?.severity ?? 'info'}
          onClose={() => setToast(undefined)}
          variant="filled"
          action={
            toast?.label && toast.handler ? (
              <Button
                color="inherit"
                size="small"
                onClick={() => {
                  toast.session?.emit([], { handler: toast.handler!, payload: toast.payload ?? {} })
                  setToast(undefined)
                }}
              >
                {toast.label}
              </Button>
            ) : undefined
          }
        >
          {toast?.message}
        </Alert>
      </Snackbar>
    </UiHostContext.Provider>
  )
}

export default AppHost
