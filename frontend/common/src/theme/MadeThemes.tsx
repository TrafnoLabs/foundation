// The themes people made (forge 82g-1), followed while somebody is signed in
// and put among the app's own on all three points, as custom:<id>.

import { useEffect, useMemo } from 'react'
import { useQuery } from '../live/index.ts'
import { userIdOf } from '../session/permissions.ts'
import { useSession } from '../session/session.ts'
import { contributeTheme } from './contribute.ts'
import { choiceIdOf, type MadeTheme } from './made.ts'

export function useMadeThemes(): { themes?: MadeTheme[]; mine: (t: MadeTheme) => boolean } {
  const { data } = useQuery<{ themes: MadeTheme[] }>('themes.list')
  const user = userIdOf(useSession())
  return useMemo(() => ({ themes: data?.themes, mine: (t) => t.owner === user }), [data, user])
}

export default function MadeThemes({ onKnown }: { onKnown: (known: boolean) => void }) {
  const { themes, mine } = useMadeThemes()
  useEffect(() => {
    const undo = (themes ?? []).map((t) =>
      contributeTheme({ id: choiceIdOf(t.id), source: 'theme', order: mine(t) ? 900 : 950, title: t.title, tokens: t.tokens, owner: mine(t) ? 'mine' : 'team' }),
    )
    return () => undo.forEach((u) => u())
  }, [themes, mine])
  const known = !!themes
  useEffect(() => {
    onKnown(known)
    return () => onKnown(false)
  }, [known, onKnown])
  return null
}
