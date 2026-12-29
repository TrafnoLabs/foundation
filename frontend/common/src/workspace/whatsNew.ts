// The apps What's New lists in the main menu (forge 89k): those installed or
// updated since the person last opened them. What they have seen is theirs,
// not a workspace's, so it is kept on their Default workspace.

import { useCallback, useEffect, useMemo, useRef } from 'react'
import { live } from '../live/index.ts'
import { log } from '../logging/Logger.ts'
import { useInstalledApps } from '../ui/editorKinds.ts'
import { workbenchContext } from '../workbench/context/WorkbenchContextStore.ts'
import { newsOf, readSeen, type News } from './menuModel.ts'
import { appLinkOf } from './recentApps.ts'
import { useWorkspace } from './workspaceStore.ts'

const newsLog = log.In('workspace').Tags('news')

export interface AppNews {
  app: string
  link: string // its entry in the menu's Apps section
  version: number
  news: News
  updatedAt: string
}

// links are the entries the person may open
export function useWhatsNew(links: ReadonlySet<string>): { list: AppNews[]; seen: (list: readonly AppNews[]) => void } {
  const { workspaces } = useWorkspace()
  const { apps } = useInstalledApps()
  const home = workspaces.find((w) => w.isDefault)
  const list = useMemo(() => {
    if (!home) return []
    const seen = readSeen(home.seen)
    const began = Date.parse(home.createdAt ?? '') || 0
    const now = Date.now()
    return apps
      .flatMap((a) => {
        const link = `command:open-app-${a.id}`
        const news = links.has(link) ? newsOf(a, seen, began, now) : undefined
        return news ? [{ app: a.id, link, version: a.version ?? 0, news, updatedAt: a.updatedAt ?? '' }] : []
      })
      .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt) || a.app.localeCompare(b.app))
  }, [home, apps, links])

  const id = home?.id
  const seen = useCallback(
    (of: readonly AppNews[]) => {
      if (!id || of.length === 0) return
      live
        .command('workspace.seen', id, { apps: Object.fromEntries(of.map((n) => [n.app, n.version])) })
        .catch((err) => newsLog.fromError(err).warn('cannot remember which new apps were seen'))
    },
    [id],
  )

  // Going to a tab of the app is seeing it, however it was opened; a tab that
  // was in front already, or comes back with the page, is not
  const now = useRef({ list, seen })
  useEffect(() => {
    now.current = { list, seen }
  })
  useEffect(() => {
    let last = workbenchContext.getState().focused
    return workbenchContext.subscribe(() => {
      const { focused, editors } = workbenchContext.getState()
      if (focused === last) return
      const first = last === undefined
      last = focused
      const link = appLinkOf(editors.find((e) => e.tab === focused)?.kind)
      if (!first && link) now.current.seen(now.current.list.filter((n) => n.link === link))
    })
  }, [])
  return { list, seen }
}
