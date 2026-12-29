import type { TenantExport } from '../../services/Tenants.ts'

// moving tells whether a copy is still being made, so its list is read again.
export const moving = (e: TenantExport) => e.state === 'waiting' || e.state === 'running'

// copyTitle names a copy: whose things it holds, and from where.
export const copyTitle = (e: TenantExport) => `${e.mine || e.parting ? 'What you made' : 'Everything'} in ${e.tenant || 'a tenant'}`

// copyState says how a copy that cannot be downloaded stands.
export function copyState(e: TenantExport): string {
  if (e.state === 'waiting') return 'Begins in a moment'
  if (e.state === 'running') return e.step ? `Being made: ${e.step}` : 'Being made'
  return e.error || (e.parting ? 'It could not be made.' : 'It could not be made. Ask for it again.')
}
