// Draws an app in the themes its person chose (forge 82a). Used once, around
// everything: it reads the ui.theme setting and the workspace's own choice
// (forge 82j) once there is a session, resolves them over the contributed themes, and gives MUI its theme and the page the
// variables tabs and canvases are coloured by.

import 'flexlayout-react/style/light.css'
import './layout.css'
import { useEffect, useLayoutEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from 'react'
import { ThemeProvider } from '@mui/material'
import { useSession } from '../session/session.ts'
import { useConfig } from '../settings/configStore.ts'
import { useContributions } from '../workbench/extensions/index.ts'
import { useWorkspace } from '../workspace/workspaceStore.ts'
import { ThemesContext, type DrawnThemes } from './context.ts'
import { appVars, complete, flowVars, layoutVars, type Vars } from './derive.ts'
import { fontFamily, fontsReady, headingSpacing, headingWords } from './fonts.ts'
import { buildTheme } from './look.ts'
import { appThemes, flowThemes, layoutThemes, type AppTheme } from './points.ts'
import MadeThemes from './MadeThemes.tsx'
import { painted } from './painted.ts'
import { readRemembered, remember } from './remembered.ts'
import { choiceIn, resolveThemes } from './resolve.ts'
import { themeSection } from './setting.ts'
import { themeStore, useThemeState } from './themeStore.ts'
import TrialBar from './TrialBar.tsx'
import type { Mode } from './tokens.ts'

const dark = typeof window.matchMedia === 'function' ? window.matchMedia('(prefers-color-scheme: dark)') : undefined
const onSystem = (l: () => void) => {
  dark?.addEventListener('change', l)
  return () => dark?.removeEventListener('change', l)
}
const useSystemMode = (): Mode => useSyncExternalStore(onSystem, () => (dark?.matches ? 'dark' : 'light'))

// The setting and the workspace's own over it, once somebody may read them.
// Nothing is drawn from the setting alone while the workspaces are on their
// way, which would show another workspace's look for a moment.
function FollowSetting() {
  const { view } = useConfig(themeSection)
  const { loaded, failed, current } = useWorkspace()
  const value = view?.value
  const own = current?.theme
  const known = loaded || failed
  useEffect(() => {
    if (value && known) themeStore.chosen(choiceIn(value, own))
  }, [value, known, own])
  return null
}

// A made theme is known here before its query answers, or without a session,
// from what this browser remembers; once the list is known, one that is not
// on it was deleted or is no longer shared
function useAppThemes(known: boolean): readonly AppTheme[] {
  const all = useContributions(appThemes)
  return useMemo(() => {
    const made = known ? undefined : readRemembered()?.made
    if (!made || all.some((t) => t.id === made.id)) return all
    return [...all, { id: made.id, source: 'theme', title: made.title, tokens: made.tokens }]
  }, [all, known])
}

const surface = (t: AppTheme, vars: Vars) => ({ id: t.id, source: t.source, title: t.title, mode: t.tokens.mode, vars })

export default function ThemeHost({ children }: { children: ReactNode }) {
  const { status } = useSession()
  const active = status === 'signedIn' || status === 'singleUser'
  const { choice, trial } = useThemeState()
  const system = useSystemMode()
  const [known, setKnown] = useState(false)
  const app = useAppThemes(known)
  const layout = useContributions(layoutThemes)
  const flow = useContributions(flowThemes)
  const wanted = useMemo<DrawnThemes>(() => {
    const r = resolveThemes(choice, { app, layout, flow }, system)
    // The remembered made theme has no surfaces of its own contributed yet
    const known = layout.some((l) => l.id === r.app.id)
    if (!trial && known) return r
    const t = trial?.theme ?? r.app
    return {
      app: t,
      layout: choice.layout === 'match' ? surface(t, layoutVars(t.tokens)) : r.layout,
      flow: choice.flow === 'match' ? surface(t, flowVars(t.tokens)) : r.flow,
    }
  }, [choice, app, layout, flow, system, trial])

  // The theme before stays until the next one's fonts are here, so text does
  // not move twice
  const [drawn, setDrawn] = useState(wanted)
  useEffect(() => {
    let alive = true
    void fontsReady(wanted.app.tokens, wanted.app.fonts).then(() => alive && setDrawn(wanted))
    return () => {
      alive = false
    }
  }, [wanted])

  const mui = useMemo(() => buildTheme(drawn.app), [drawn.app])
  useLayoutEffect(() => paint(drawn), [drawn])
  useEffect(() => {
    if (trial) return
    const { tokens, id, title, owner } = drawn.app
    remember({ choice, mode: tokens.mode, background: pageOf(drawn.app).bg, text: tokens.quiet, ...(owner && { made: { id, title, tokens } }) })
  }, [drawn, choice, trial])

  return (
    <ThemesContext value={drawn}>
      {/* no storageManager: MUI would keep a mode of its own in this browser */}
      <ThemeProvider theme={mui} storageManager={null} disableTransitionOnChange>
        {active && <FollowSetting />}
        {active && <MadeThemes onKnown={setKnown} />}
        {children}
        <TrialBar />
      </ThemeProvider>
    </ThemesContext>
  )
}

const plain = (t: AppTheme) => t.id === 'light' || t.id === 'dark'

function pageOf(t: AppTheme) {
  return { bg: plain(t) ? (t.id === 'dark' ? '#16171d' : '#ffffff') : t.tokens.background }
}

// index.css's variables. Light and Dark keep the values written there.
function pageVars(t: AppTheme): Vars {
  if (plain(t)) return {}
  const c = complete(t.tokens)
  return {
    '--text': c.quiet,
    '--text-h': c.text,
    '--bg': c.background,
    '--border': c.line,
    '--code-bg': c.bar,
    '--accent': c.accent,
    '--sans': fontFamily(c.bodyFont),
    '--heading': fontFamily(c.headingFont),
    '--heading-spacing': headingSpacing(c.headingFont),
    '--heading-words': headingWords(c.headingFont),
  }
}

let set: string[] = []

function paint({ app, layout, flow }: DrawnThemes) {
  const root = document.documentElement
  for (const k of set) root.style.removeProperty(k)
  // What boot.ts left
  root.style.removeProperty('--bg')
  root.style.removeProperty('--text')
  const vars = { ...pageVars(app), ...appVars(app.tokens), ...layout.vars, ...flow.vars }
  for (const [k, v] of Object.entries(vars)) root.style.setProperty(k, v)
  set = Object.keys(vars)
  root.dataset.mode = app.tokens.mode
  root.dataset.theme = app.id
  root.dataset.layoutTheme = layout.id
  root.dataset.flowTheme = flow.id
  painted({ id: app.id, tokens: app.tokens })
}
