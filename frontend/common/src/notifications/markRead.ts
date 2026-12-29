// Marks one of the person's notifications read, in the tenant they are in
import { live } from '../live/index.ts'
import { log } from '../logging/Logger.ts'

export function markRead(id: string) {
  live.command('record.update', id, { entity: 'notification', set: { read: true } }).catch((err) => log.In('notifications').fromError(err).warn('cannot mark a notification read'))
}
