// What the signed-in user may do, for hiding or disabling what they may not
// (documentation/RBAC.md › Services: useCan). The server's check is
// authoritative; this mirrors its rules over the user's grants from
// GET /authz/me: a grant on a path covers it and everything under it, the
// self actions need no grant, a user-owned type under "user:<id>" is
// theirs, an app's role holds its scoped permissions only on its scope, and
// a fenced type's records under an app are reached only past the fence. A
// grant on the whole server ends at a personal tenant (closed).
// They are followed over the live connection (authz.me), so being added to
// a group shows what it gives at once (forge 88f).

import { useEffect, useSyncExternalStore } from 'react'
import { Authz, type MeResponse } from '../services/Authz.ts'
import { live } from '../live/LiveConnection.ts'
import { log } from '../logging/Logger.ts'
import { session, useSession, type SessionState } from './session.ts'

const permissionsLog = log.In('authz').Tags('permissions')

let me: MeResponse | undefined
let loading: Promise<void> | undefined
let unfollow: (() => void) | undefined
const listeners = new Set<() => void>()

function set(next: MeResponse | undefined) {
  me = next
  for (const l of listeners) l()
}

// Keeps the permissions current from here on, until the user changes
function follow() {
  unfollow ??= live.subscribe('authz.me', {}, {
    onSnapshot: (data) => {
      set(data as MeResponse)
      live.askAgain() // for queries they may read now
    },
    onChange: () => {},
    onError: () => {
      unfollow?.()
      unfollow = undefined // the next load tries again
    },
  })
}

export const permissions = {
  get: () => me,

  subscribe(listener: () => void) {
    listeners.add(listener)
    return () => listeners.delete(listener)
  },

  // Loads (or reloads, after a grant changed) the user's permissions
  load(): Promise<void> {
    loading ??= (async () => {
      try {
        set(await Authz.me())
        follow()
      } catch (err) {
        permissionsLog.fromError(err).warn('cannot read your permissions')
        set(undefined)
      } finally {
        loading = undefined
      }
    })()
    return loading
  },
}

// Drop what the last user could do when the session changes hands
let lastUser: string | undefined
session.subscribe(() => {
  const s = session.get()
  const user = s.status === 'signedIn' ? s.account?.user.id : s.status
  if (user !== lastUser) {
    lastUser = user
    unfollow?.()
    unfollow = undefined
    set(undefined)
  }
})

function segments(path: string): string[] {
  const p = path.replace(/^\/+|\/+$/g, '')
  if (p === '' || p === 'app') return []
  return p.replace(/^app\//, '').split('/')
}

// can mirrors the server's check of action ("<type>.<action>") on resource
export function can(p: MeResponse | undefined, userId: string | undefined, action: string, resource: string): boolean {
  if (!p) return false
  if (p.all || p.self.includes(action)) return true
  const path = segments(resource)
  const type = action.split('.')[0]
  if (userId && p.ownedTypes.includes(type) && path.includes(`user:${userId}`)) return true
  const fence = p.fences?.[type]
  return p.grants.some((h) => {
    if (h.grant.expiresAt && Date.parse(h.grant.expiresAt) <= Date.now()) return false
    const g = segments(h.grant.resource)
    if (g.length === 0 && p.closed?.includes(path[0])) return false
    if (!(g.every((s, i) => path[i] === s) && g.length <= path.length && holdsOn(h.permissions, action, path))) return false
    return !fence || h.crossesFences || path.slice(g.length).every((s) => !s.startsWith(`${fence}:`) || s === `${fence}:${h.app}` || namesOn(h.permissions, action, path, s))
  })
}

// namesOn mirrors authz.Role.NamesOn: a scoped permission holding action on
// path whose scope names seg crosses the fence at seg (forge 40f: an app's
// role on a required app's type)
function namesOn(perms: string[], action: string, path: string[], seg: string): boolean {
  return perms.some((p) => {
    const i = p.lastIndexOf('/')
    return i > 0 && p.slice(i + 1) === action && p.slice(0, i).split('/').includes(seg) && holdsOn([p], action, path)
  })
}

// holdsOn mirrors authz.Role.HoldsOn: a plain permission anywhere, a scoped
// one ("app:tasks/entity:task/record.read") only on its scope below the tenant
function holdsOn(perms: string[], action: string, path: string[]): boolean {
  if (perms.includes(action)) return true
  const below = path[0]?.startsWith('tenant:') ? path.slice(1) : path
  return perms.some((p) => {
    const i = p.lastIndexOf('/')
    if (i <= 0 || p.slice(i + 1) !== action) return false
    const scope = p.slice(0, i).split('/')
    return scope.length <= below.length && scope.every((s, j) => below[j] === s)
  })
}

// The user's ID as the server sees it: the reserved first user in
// single-user mode
export function userIdOf(s: SessionState): string | undefined {
  return s.status === 'singleUser' ? '1' : s.account?.user.id
}

// The resource path of the user's tenant, e.g. "tenant:1"
export function tenantOf(s: SessionState): string {
  return `tenant:${s.account?.tenantId ?? '1'}`
}

export type Can = (action: string, resource?: string) => boolean

// useCan gives a function telling whether the user may do an action on a
// resource (their tenant when none is given), loading the permissions once
export function useCan(): Can {
  const s = useSession()
  const p = useSyncExternalStore(permissions.subscribe, permissions.get)
  const ready = s.status === 'signedIn' || s.status === 'singleUser'
  useEffect(() => {
    if (ready && !permissions.get()) void permissions.load()
  }, [ready, p])
  const user = userIdOf(s)
  const tenant = tenantOf(s)
  return (action, resource) => can(p, user, action, resource ?? tenant)
}

// canIn reads a contribution context's can (the main menu passes
// useCan's): whether a command's when() should show it
export function canIn(ctx: Record<string, unknown>, action: string, resource?: string): boolean {
  return typeof ctx.can === 'function' && (ctx.can as Can)(action, resource)
}
