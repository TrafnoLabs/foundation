// Asks Administration › Tenants to show a tenant's applications. The
// request waits until the editor is there, even when its tab is new.

let pending: string | undefined
const listeners = new Set<(tenant: string) => void>()

export function showApplications(tenant: string) {
  if (listeners.size === 0) pending = tenant
  for (const listener of listeners) listener(tenant)
}

export function onShowApplications(listener: (tenant: string) => void): () => void {
  listeners.add(listener)
  if (pending !== undefined) listener(pending)
  pending = undefined
  return () => listeners.delete(listener)
}
