import type { TenantRemoval } from '../../services/Tenants.ts'

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

// What the entry of the deleted tenants says under its name: what waits for
// somebody first.
export function deletedText(removals: TenantRemoval[], now = new Date()): string {
  const stuck = removals.filter((r) => r.problem).length
  const due = removals.filter((r) => isDue(r, now)).length
  const kept = removals.filter((r) => r.state === 'closed').length - due
  const going = removals.filter((r) => r.state === 'running').length - stuck
  const parts = [
    stuck ? `${stuck} not removed yet` : '',
    due ? `${count(due, 'waits', 'wait')} to be removed` : '',
    going > 0 ? `${going} being removed` : '',
    kept ? `${kept} kept for now` : '',
  ].filter(Boolean)
  return parts.join(', ') || `${removals.length} removed`
}

// isDue tells whether nothing but somebody's word keeps a deleted tenant's
// data any more.
export function isDue(r: TenantRemoval, now = new Date()): boolean {
  return r.state === 'closed' && !r.ordered && (!r.removeAt || new Date(r.removeAt) <= now)
}

// sameName tells whether what was typed names the tenant, however it is
// spaced or capitalized.
export function sameName(typed: string, name: string): boolean {
  const plain = (s: string) => s.trim().replace(/\s+/g, ' ').toLocaleLowerCase()
  return plain(typed) !== '' && plain(typed) === plain(name)
}
