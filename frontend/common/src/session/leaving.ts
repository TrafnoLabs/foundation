import type { HeldTenant, LeavingResponse } from '../services/Identity.ts'

// What keeps an account from being deleted (forge 88k-9), told the same way
// as the server decides it (identity/leaving, Settle.Settled).

// Why a tenant cannot go with the account; undefined when it can
export function inTheWay(t: HeldTenant): string | undefined {
  if (t.stays && t.personal) return `Others are in ${t.name}. Close it in Account › Tenants, or hand it over there, first.`
  if (t.stays) return `${t.name} cannot be deleted, and nobody else owns it. Make somebody else its Owner first.`
  if (t.paid) return `${t.name} has a subscription. End it first, or make somebody else its Owner.`
  return undefined
}

export function settled(look: Pick<LeavingResponse, 'lastAdmin' | 'tenants'>, chosen: string[]): boolean {
  return !look.lastAdmin && look.tenants.every((t) => !inTheWay(t) && chosen.includes(t.id))
}
