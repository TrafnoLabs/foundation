// What the main menu lists (forge 89a): the commands with a section and the
// side views, grouped by section, each under the link a favorite of it has.

import type { ComponentType } from 'react'
import { useContributions, type Contribution } from '../../workbench/extensions/index.ts'
import { commands, menuSections, sideViews, type CommandContribution, type MenuSectionContribution, type SideViewContribution } from '../../workbench/points.ts'
import { commandLink, targetOf, viewLink, type Favorite } from '../../favorites/favorites.ts'
import { iconComponent } from '../../ui/renderers/mui/iconMap.ts'
import { useSession } from '../../session/session.ts'
import { byTitle } from '../../workspace/recentApps.ts'
import { useCan } from '../../session/permissions.ts'

export type MenuIcon = ComponentType<{ fontSize?: 'small' | 'medium' }>

export interface MenuEntry {
  link: string
  title: string
  icon?: MenuIcon
  section: string
  command?: CommandContribution
  view?: SideViewContribution
}

export interface MenuSection {
  id: string
  icon: MenuIcon
  entries: MenuEntry[]
}

// The section listed by name, its last used entries first (forge 89h)
export const appsId = 'Apps'

// Its entries stand above Favorites, in no fold (forge 89k: My day)
export const topId = 'Top of the menu'

const order = (c: Contribution) => c.order ?? 1000

// The menu's sections in order, those with nothing in them left out. A
// command's or view's when() sees { can, tenantId, tenants }: useCan's check of what
// the user may do (canIn reads it), and the active tenant ('1' in
// single-user mode) and how many tenants they may switch between.
export function useMenuSections(): MenuSection[] {
  const s = useSession()
  const can = useCan()
  const ctx = { can, tenantId: s.account?.tenantId ?? '1', tenants: s.account?.tenants.length ?? 1 }
  const cs = useContributions(commands, ctx)
  const vs = useContributions(sideViews, ctx)
  const known = useContributions(menuSections, ctx)
  const all: { at: number; entry: MenuEntry }[] = []
  for (const c of cs) if (c.section) all.push({ at: order(c), entry: { link: commandLink(c.id), title: c.title, icon: c.icon, section: c.section, command: c } })
  for (const v of vs) all.push({ at: order(v), entry: { link: viewLink(v.id), title: v.title, icon: v.icon, section: v.section, view: v } })
  all.sort((a, b) => a.at - b.at)
  const by = new Map<string, MenuEntry[]>(known.map((k) => [k.id, []]))
  // a section nobody declared goes after the others
  for (const { entry } of all) by.set(entry.section, [...(by.get(entry.section) ?? []), entry])
  by.get(appsId)?.sort(byTitle)
  const declared = new Map<string, MenuSectionContribution>(known.map((k) => [k.id, k]))
  return [...by]
    .filter(([, entries]) => entries.length > 0)
    .map(([id, entries]) => ({ id, entries, icon: declared.get(id)?.icon ?? iconOf(undefined) }))
}

// One component per icon name, so drawing an entry again does not remount it
const icons = new Map<string, MenuIcon>()

export function iconOf(name: string | undefined): MenuIcon {
  const key = name ?? ''
  const found = icons.get(key)
  if (found) return found
  const made = iconComponent(name)
  icons.set(key, made)
  return made
}

// A favorite as the menu draws it, or undefined when the person cannot open
// it now: its command or view is gone, or not theirs to use
export interface ShownFavorite {
  favorite: Favorite
  title: string
  icon: MenuIcon
  entry?: MenuEntry // the menu's own entry, for a command or a whole view
  view?: { view: SideViewContribution; at?: string }
}

export function showFavorite(f: Favorite, sections: readonly MenuSection[]): ShownFavorite | undefined {
  const t = targetOf(f.link)
  if (!t) return undefined
  if (t.kind === 'subject') return { favorite: f, title: f.title, icon: iconOf(f.icon ?? 'star') }
  const entries = sections.flatMap((s) => s.entries)
  if (t.kind === 'command') {
    const entry = entries.find((e) => e.command?.id === t.id)
    return entry && { favorite: f, title: entry.title, icon: entry.icon ?? iconOf(f.icon), entry }
  }
  const entry = entries.find((e) => e.view?.id === t.id)
  if (!entry?.view) return undefined
  return { favorite: f, title: t.at ? f.title : entry.title, icon: f.icon ? iconOf(f.icon) : (entry.icon ?? iconOf(undefined)), entry: t.at ? undefined : entry, view: { view: entry.view, at: t.at } }
}
