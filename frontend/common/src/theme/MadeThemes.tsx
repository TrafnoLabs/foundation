// The themes people made (forge 82g-1), followed while somebody is signed in
// and put among the app's own on all three points, as custom:<id>.

import { useEffect } from 'react'
import { contributeTheme } from './contribute.ts'
import { choiceIdOf } from './made.ts'
import { useMadeThemes } from './useMadeThemes.ts'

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
