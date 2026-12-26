// A person's favorites (forge 89b) in pure functions, tested by node --test:
// what one is and what its link opens. Each workspace has its own
// (workspace.favorite changes them), so switching workspaces switches them.

export interface Favorite {
  // What tells two apart. command:<id> (a workbench.command), view:<id>[/<place>] (a
  // workbench.sideView), or a workbench: link to a subject
  link: string
  title: string // as it was when added; a command's or view's own title wins
  icon?: string // a name iconComponent knows, for what has no icon of its own
}

export type FavoriteTarget =
  | { kind: 'command'; id: string }
  | { kind: 'view'; id: string; at?: string }
  | { kind: 'subject'; href: string }

export function commandLink(id: string): string {
  return `command:${id}`
}

export function viewLink(id: string, at?: string): string {
  return at ? `view:${id}/${encodeURIComponent(at)}` : `view:${id}`
}

// What a link opens, or undefined when it is none of the three kinds
export function targetOf(link: string): FavoriteTarget | undefined {
  if (link.startsWith('workbench:')) return { kind: 'subject', href: link }
  if (link.startsWith('command:') && link.length > 8) return { kind: 'command', id: link.slice(8) }
  if (!link.startsWith('view:') || link.length === 5) return undefined
  const rest = link.slice(5)
  const slash = rest.indexOf('/')
  if (slash < 0) return { kind: 'view', id: rest }
  if (slash === 0 || slash === rest.length - 1) return undefined
  try {
    return { kind: 'view', id: rest.slice(0, slash), at: decodeURIComponent(rest.slice(slash + 1)) }
  } catch {
    return undefined
  }
}

// The address that opens a favorite's subject in a browser (forge 26m-4), to
// send to somebody; nothing for a command or a view, which are the person's own
export function linkAddress(f: Pick<Favorite, 'link'>, origin: string = location.origin): string | undefined {
  return f.link.startsWith('workbench:') ? `${origin}/workbench?open=${encodeURIComponent(f.link)}` : undefined
}

// A workspace's stored favorites, dropping what is malformed or there twice
export function readFavorites(items: unknown): Favorite[] {
  if (!Array.isArray(items)) return []
  const seen = new Set<string>()
  return items.filter((f: Partial<Favorite> | null): f is Favorite => {
    if (!f || typeof f.link !== 'string' || typeof f.title !== 'string' || !targetOf(f.link)) return false
    return !seen.has(f.link) && !!seen.add(f.link)
  })
}
