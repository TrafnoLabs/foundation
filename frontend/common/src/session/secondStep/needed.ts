// Saving a password, a key or a sign-in of another service needs two-factor
// sign-in on one's own account (forge 88l-4). The server refuses it with
// second_factor_needed; whatever saves one does it in withSecondStep, which
// then offers to set it up and saves again. SecondStepHost draws the dialog.

import { ServiceError } from '../../services/http/client.ts'

let ask: ((answer: (added: boolean) => void, why?: string) => void) | undefined
let waiting: Promise<boolean> | undefined

// hostSecondStep is SecondStepHost's: it opens the dialog when asked.
export function hostSecondStep(open: typeof ask): () => void {
  ask = open
  return () => {
    if (ask === open) ask = undefined
  }
}

export const secondStepNeeded = (err: unknown): boolean => err instanceof ServiceError && err.errorCode === 'second_factor_needed'

// withSecondStep does work, and does it again once the person has set up
// two-factor sign-in when it was refused for want of it. It fails as work did
// when they do not. why is what the dialog says, when it is not for a secret.
export async function withSecondStep<T>(work: () => Promise<T>, why?: string): Promise<T> {
  try {
    return await work()
  } catch (err) {
    if (!ask || !secondStepNeeded(err)) throw err
    const open = ask
    waiting ??= new Promise<boolean>((resolve) => open(resolve, why)).finally(() => {
      waiting = undefined
    })
    if (!(await waiting)) throw err
  }
  return work()
}
