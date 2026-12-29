// What of the main menu is open (forge 89k), in pure functions tested by
// node --test. The menu starts folded: Favorites and What's New are open,
// Apps is closed, and so is Advanced, which holds the other sections, each
// closed too. What the person
// opens is kept with the release it was opened in, so after an upgrade of
// Axiom the menu is folded again.

export const favoritesId = 'Favorites'
export const newsId = "What's New"
export const advancedId = 'Advanced'

export interface MenuState {
  collapsed?: boolean
  open?: Record<string, boolean> // the sections the person opened or closed
  release?: string // the version of Axiom they did it in
}

// The version of Axiom in a page's head; '' outside a release
export function releaseOf(doc: { querySelector(s: string): { getAttribute(n: string): string | null } | null }): string {
  return doc.querySelector('meta[name="axiom-version"]')?.getAttribute('content') ?? ''
}

// What was opened in this release. A page outside a release keeps it all,
// having nothing to tell an upgrade by.
export function openIn(menu: MenuState, release: string): Record<string, boolean> {
  return release === '' || menu.release === release ? (menu.open ?? {}) : {}
}

export function isOpen(menu: MenuState, release: string, id: string): boolean {
  return openIn(menu, release)[id] ?? (id === favoritesId || id === newsId)
}

// The menu after a change, as the server's workspace.menu makes it
export function changed(menu: MenuState, release: string, patch: Pick<MenuState, 'collapsed' | 'open'>): MenuState {
  return { ...menu, ...patch, open: { ...openIn(menu, release), ...patch.open }, ...(release ? { release } : {}) }
}

// An app as ui.editorKinds sends it: the version installed here, and since
// when it is installed and has it. A Go app has none.
export interface NewsApp {
  id: string
  version?: number
  installedAt?: string
  updatedAt?: string
}

export type News = 'new' | 'updated'

export const newsDays = 14
const day = 86_400_000
// The apps of a person's first hour came with their tenant: nothing is new yet
const firstHour = 3_600_000

// What is new to the person about an app: installed or updated in the last
// two weeks, after they began, in a version they have not seen.
export function newsOf(app: NewsApp, seen: Readonly<Record<string, number>>, began: number, now: number): News | undefined {
  const installed = Date.parse(app.installedAt ?? '')
  const updated = Date.parse(app.updatedAt ?? '')
  const recent = (at: number) => at > began + firstHour && now - at < newsDays * day
  if (!app.version || !recent(updated) || (seen[app.id] ?? 0) >= app.version) return undefined
  return recent(installed) && !seen[app.id] ? 'new' : 'updated'
}

// The stored versions, dropping what is malformed
export function readSeen(v: unknown): Record<string, number> {
  if (!v || typeof v !== 'object') return {}
  return Object.fromEntries(Object.entries(v).filter((e): e is [string, number] => typeof e[1] === 'number'))
}
