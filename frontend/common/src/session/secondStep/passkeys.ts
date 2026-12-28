import { useEffect, useState } from 'react'
import { Identity, type PasskeyAnswer, type PasskeyFor } from '../../services/Identity.ts'
import { optionsOf, textOf } from './bytes.ts'

// Passkeys and security keys in the browser (forge 88l-5).

let host: Promise<string> | undefined

// Whether this page may use them: a browser that can, over https, on the
// host the server's passkeys belong to.
async function passkeysHere(): Promise<boolean> {
  if (!window.isSecureContext || !window.PublicKeyCredential) return false
  host ??= Identity.status().then((s) => s.passkeyHost ?? '')
  try {
    return (await host) === location.hostname
  } catch {
    host = undefined // asked again next time
    return false
  }
}

// usePasskeys is undefined until it is known.
export function usePasskeys(): boolean | undefined {
  const [here, setHere] = useState<boolean>()
  useEffect(() => {
    let gone = false
    void passkeysHere().then((yes) => !gone && setHere(yes))
    return () => {
      gone = true
    }
  }, [])
  return here
}

// What to say when the browser's own dialog ended without an answer. It
// does not tell a page why, so that a site cannot learn who has a passkey.
function said(err: unknown): Error {
  const name = (err as Error)?.name
  if (name === 'NotAllowedError' || name === 'AbortError') return new Error('The passkey was not used: it was cancelled, took too long, or is not on this device.')
  if (name === 'InvalidStateError') return new Error('This device already has a passkey for your account.')
  return err as Error
}

// getPasskey asks for a passkey, for a sign-in (its step, or alone) or to
// confirm who is signed in.
export async function getPasskey(about: Exclude<PasskeyFor, 'add'>, stepId?: string): Promise<PasskeyAnswer> {
  const q = await Identity.askPasskey(about, stepId)
  let c: PublicKeyCredential
  try {
    c = (await navigator.credentials.get({ publicKey: optionsOf(q.options) as unknown as PublicKeyCredentialRequestOptions })) as PublicKeyCredential
  } catch (err) {
    throw said(err)
  }
  const r = c.response as AuthenticatorAssertionResponse
  return {
    asked: q.asked,
    answer: {
      id: c.id, rawId: textOf(c.rawId), type: c.type, clientExtensionResults: {},
      response: { clientDataJSON: textOf(r.clientDataJSON), authenticatorData: textOf(r.authenticatorData), signature: textOf(r.signature), userHandle: textOf(r.userHandle) },
    },
  }
}

// makePasskey makes a new passkey of who is signed in.
export async function makePasskey(): Promise<PasskeyAnswer> {
  const q = await Identity.askPasskey('add')
  let c: PublicKeyCredential
  try {
    c = (await navigator.credentials.create({ publicKey: optionsOf(q.options) as unknown as PublicKeyCredentialCreationOptions })) as PublicKeyCredential
  } catch (err) {
    throw said(err)
  }
  const r = c.response as AuthenticatorAttestationResponse
  return {
    asked: q.asked,
    answer: {
      id: c.id, rawId: textOf(c.rawId), type: c.type, clientExtensionResults: {},
      response: { clientDataJSON: textOf(r.clientDataJSON), attestationObject: textOf(r.attestationObject), transports: r.getTransports?.() },
    },
  }
}
