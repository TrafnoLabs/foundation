import { useCan } from '../session/permissions.ts'
import { useSetting } from '../settings/configStore.ts'

// Whether answers from Google may be turned on in a chat mode (forge 67d):
// the tenant has them, and the person and the mode may search the web. The
// server decides again at each message.
export function useMayAnswerFromGoogle(mode: string | undefined): boolean {
  const on = useSetting<boolean>('web.search', 'google', 'user') === true
  const modes = useSetting<string[]>('web.search', 'modes', 'user') ?? []
  const allowed = useCan()('web.search')
  return on && allowed && !!mode && modes.includes(mode)
}
