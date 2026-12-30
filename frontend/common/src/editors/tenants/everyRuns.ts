import { useSyncExternalStore } from 'react'
import { AppCatalog, type TenantApp } from '../../services/AppCatalog.ts'
import { changeEvery, type EveryKind, type EveryRun } from './everyApp.ts'

// The run of each tenant (forge 099-142), kept here so that it goes on, and
// its result waits, while another tab of the tenant is looked at
const runs = new Map<string, EveryRun>()
const stops = new Set<string>()
const listeners = new Set<() => void>()

function set(tenant: string, run?: EveryRun) {
  if (run) runs.set(tenant, { ...run, stopping: stops.has(tenant) })
  else runs.delete(tenant)
  for (const l of listeners) l()
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => listeners.delete(l)
}

export const everyRuns = {
  use: (tenant: string) => useSyncExternalStore(subscribe, () => runs.get(tenant)),
  start(kind: EveryKind, tenant: string, apps: TenantApp[], needed?: (app: string) => boolean) {
    if (runs.get(tenant)?.now) return
    stops.delete(tenant)
    void changeEvery(kind, tenant, apps, { tell: (run) => set(tenant, run), stop: () => stops.has(tenant), needed, catalog: AppCatalog })
  },
  // After the application being changed
  stop(tenant: string) {
    stops.add(tenant)
    set(tenant, runs.get(tenant))
  },
  dismiss: (tenant: string) => set(tenant),
}
