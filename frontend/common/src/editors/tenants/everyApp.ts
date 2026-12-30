// Installing everything a tenant is offered, or updating everything that is
// behind (forge 099-142): one application after another, each by the
// catalog's own request, so a failure of one leaves the others as they are.

import type { AppCatalog, TenantApp } from '../../services/AppCatalog.ts'

export type EveryKind = 'install' | 'upgrade'

export interface EveryRun {
  kind: EveryKind
  total: number
  at: number // how many are behind it
  now?: string // the one being changed; undefined once it is over
  stopping: boolean
  done: string[] // names
  kept: { app: string; name: string; what: string[] }[] // where both changed one thing and the tenant's stayed
  failed: { app: string; name: string; why: string }[]
  left: number // not tried, since it was stopped or the server could not be reached
}

// What "everything that is offered" installs: not an application the tenant
// made itself, which nobody offers
export const installable = (apps: TenantApp[]) => apps.filter((a) => a.state === 'available' && a.offered && !a.included && a.kind !== 'tenant')

// What is behind, each after those it needs: its new pages may name what
// only their newest version has
export function upgradable(apps: TenantApp[]): TenantApp[] {
  const left = apps.filter((a) => a.update)
  const out: TenantApp[] = []
  while (left.length) {
    const i = left.findIndex((a) => !left.some((b) => b !== a && b.neededBy.includes(a.name)))
    out.push(...left.splice(Math.max(i, 0), 1))
  }
  return out
}

type Catalog = Pick<typeof AppCatalog, 'install' | 'update' | 'reviewUpdate'>

// Updates one, keeping the tenant's side of whatever both changed, and
// answers what that was
async function upgrade(app: string, tenant: string, catalog: Catalog): Promise<string[]> {
  try {
    await catalog.update(app, tenant)
    return []
  } catch (err) {
    if ((err as { errorCode?: string }).errorCode !== 'update_clashes') throw err
  }
  const clashes = (await catalog.reviewUpdate(app, tenant)).apps.flatMap((r) => r.clashes)
  await catalog.update(app, tenant, { picks: clashes.map((c) => ({ app: c.app, type: c.type, id: c.id, path: c.path, yours: true })) })
  return clashes.map((c) => `${c.part}: ${c.what}`)
}

interface Options {
  tell: (run: EveryRun) => void
  stop?: () => boolean
  needed?: (app: string) => boolean // false once another's turn changed it too
  catalog: Catalog
}

export async function changeEvery(kind: EveryKind, tenant: string, apps: TenantApp[], { tell, stop = () => false, needed = () => true, catalog }: Options): Promise<EveryRun> {
  const run: EveryRun = { kind, total: apps.length, at: 0, stopping: false, done: [], kept: [], failed: [], left: 0 }
  const here = new Set<string>() // installed along with an earlier one
  let gone = false
  for (const a of apps) {
    if (gone || stop()) {
      run.left++
      continue
    }
    tell({ ...run, now: a.name })
    try {
      if (kind === 'install') {
        if (!here.has(a.app)) for (const id of (await catalog.install(a.app, tenant)).installed) here.add(id)
      } else if (needed(a.app)) {
        const what = await upgrade(a.app, tenant, catalog)
        if (what.length) run.kept = [...run.kept, { app: a.app, name: a.name, what }]
      }
      run.done = [...run.done, a.name]
    } catch (err) {
      const { status, message } = err as { status?: number; message: string }
      run.failed = [...run.failed, { app: a.app, name: a.name, why: message }]
      gone = status === 0 || status === 401 || status === 403
    }
    run.at++
  }
  tell({ ...run })
  return run
}
