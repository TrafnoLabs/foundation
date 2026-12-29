// The tenants a person may switch to, each with their workspaces there
// (forge 89j). Kept free of React and the services so `node --test` runs its
// tests.

import { defaultWorkspaceId, type Workspace } from './current.ts'

export interface Choice {
  id: string
  name: string
  isDefault?: boolean
}

// What the workspace.everywhere query gives
export interface Everywhere {
  tenants: { id: string; name: string; personal?: boolean; workspaces: Choice[] }[]
}

export interface TenantRow {
  id: string
  name: string
  personal?: boolean // the person's own rather than a business's (forge 79a-1)
  current: boolean
  workspaces?: Choice[] // undefined until they have been read
}

// The rows of Switch Tenant…: the query's tenants once they are there (they
// know a tenant joined since the page loaded), the account's until then. This
// tenant's workspaces are the ones the tab already follows. When the query
// failed, Default is offered: every tenant has one.
export function tenantRows(
  account: { tenantId: string; tenants: { id: string; name: string; personal?: boolean }[] } | undefined,
  own: readonly Workspace[],
  everywhere: Everywhere | undefined,
  failed = false,
): TenantRow[] {
  if (!account) return []
  const tenants: { id: string; name: string; personal?: boolean; workspaces?: Choice[] }[] = everywhere?.tenants ?? account.tenants
  return tenants.map(({ id, name, personal, workspaces }) => {
    const current = id === account.tenantId
    const fallback = failed ? [{ id: defaultWorkspaceId, name: 'Default', isDefault: true }] : undefined
    return { id, name, personal, current, workspaces: current && own.length ? [...own] : (workspaces ?? fallback) }
  })
}
