import { useMemo } from 'react'
import { useQuery } from '../live/index.ts'
import { userIdOf } from '../session/permissions.ts'
import { useSession } from '../session/session.ts'
import type { MadeTheme } from './made.ts'

// The themes people made that this person sees, kept current; undefined
// until the list has come
export function useMadeThemes(): { themes?: MadeTheme[]; mine: (t: MadeTheme) => boolean } {
  const { data } = useQuery<{ themes: MadeTheme[] }>('themes.list')
  const user = userIdOf(useSession())
  return useMemo(() => ({ themes: data?.themes, mine: (t) => t.owner === user }), [data, user])
}
