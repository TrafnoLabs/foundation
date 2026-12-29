import type { CopyKind, CopyLook, CopyTarget } from '../services/CopyTo.ts'

export interface Wanted {
  kind: CopyKind
  id: string
}

const kinds: Record<string, CopyKind> = { docsPage: 'page', taskItem: 'task', idea: 'idea', calEvent: 'event' }

// thingOf is what a page's presence object, record_<entity>.<id>, names, when
// it is something that can be copied.
export function thingOf(object: string | undefined): Wanted | undefined {
  const [, entity, id] = /^record_([A-Za-z0-9]+)\.(.+)$/.exec(object ?? '') ?? []
  const kind = entity && Object.hasOwn(kinds, entity) ? kinds[entity] : undefined
  return kind && { kind, id }
}

// targetFirst is the tenant chosen at first: the only one it can go to.
export function targetFirst(look: CopyLook): string {
  const open = look.tenants.filter((t) => !t.problem)
  return open.length === 1 ? open[0].id : ''
}

// placeFirst is the place chosen at first in a tenant: its only one.
export const placeFirst = (t: CopyTarget | undefined): string => (t?.places.length === 1 ? t.places[0].id : '')

// ready tells whether everything there is to choose is chosen.
export const ready = (look: CopyLook | undefined, t: CopyTarget | undefined, place: string): boolean => !!look && !!t && !t.problem && (!look.where || t.places.some((p) => p.id === place))
