import { useEffect, useState } from 'react'
import { Alert } from '@mui/material'
import { Identity } from '../../services/Identity.ts'
import { useSession } from '../session.ts'
import { hostSecondStep } from './needed.ts'
import SecondStepSetup from './SecondStepSetup.tsx'

// Draws the set-up withSecondStep asks for, once for the whole app.
export function SecondStepHost() {
  const [answer, setAnswer] = useState<{ answer: (added: boolean) => void; why?: string }>()
  useEffect(() => hostSecondStep((resolve, why) => setAnswer({ answer: resolve, why })), [])
  if (!answer) return null
  return (
    <SecondStepSetup
      why={answer.why ?? 'Axiom keeps passwords, keys and sign-ins of other services only for accounts with two-factor sign-in, so that nobody who learns your password reaches those services too. What you were saving is saved once this is done.'}
      onClose={(added) => {
        setAnswer(undefined)
        answer.answer(added)
      }}
    />
  )
}

// SecondStepHint says beforehand, in a form that takes a password or key,
// that saving it asks for two-factor sign-in, to somebody without it.
export function SecondStepHint() {
  const { status } = useSession()
  const [needed, setNeeded] = useState(false)
  useEffect(() => {
    if (status !== 'signedIn') return
    let gone = false
    // Not knowing only leaves the line out: saving asks all the same
    Identity.factors().then((f) => !gone && setNeeded(!!f.needed), () => undefined)
    return () => {
      gone = true
    }
  }, [status])
  if (!needed) return null
  return <Alert severity="info">Saving this needs two-factor sign-in, which you have not set up. You are asked to when you save.</Alert>
}
