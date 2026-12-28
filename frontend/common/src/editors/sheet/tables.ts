// How a sheet's linked tables reach their apps (forge 80b-1): each is a live
// query read as whoever has the sheet open, and what is typed in one is a
// command of theirs.

import type { ServiceError } from '../../services/http/client.ts'
import { newRecordId } from '../../services/Records.ts'
import { CommandRejected, live } from '../../live/LiveConnection.ts'
import { applyDelta } from '../../live/useQuery.ts'
import { TableRefused, type TableData, type TableHost, type TableKind } from '../../sheets/linked.ts'

function follow<T>(query: string, params: unknown, tenant: string | undefined, on: (data: T) => void, failed: (e: ServiceError) => void): () => void {
  let data: T | undefined
  return live.subscribe(query, params, {
    onSnapshot: (d) => on((data = d as T)),
    onChange: (delta) => {
      if (delta.op !== 'reached') on((data = applyDelta(data, delta)))
    },
    onError: failed,
  }, tenant)
}

export function liveTables(tenant?: string): TableHost {
  return {
    kinds: (on) => follow<{ tables: TableKind[] }>('sheets.tables', {}, tenant, (d) => on(d.tables ?? []), () => on([])),
    follow: (kind, params, on, failed) =>
      follow<TableData | null>(kind.query, params, tenant,
        // An app says the same of what is gone and of what is not for this person
        (d) => (d ? on(d) : failed('Not shared with you, or no longer there', false)),
        (e) => (e.status === 403 ? failed(e.message, true) : failed('This table could not be read', false))),
    send: async (kind, params, write) => {
      try {
        await live.command(kind.command!, newRecordId(), { ...params, ...write }, { tenant })
      } catch (e) {
        if (e instanceof CommandRejected) throw new TableRefused(e.message, e.problems)
        const status = (e as Partial<ServiceError>).status
        throw new TableRefused(status === 403 ? 'You may look at this table but not change it' : e instanceof Error ? e.message : String(e))
      }
    },
    newKey: newRecordId,
  }
}
