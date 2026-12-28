// The questions and answers of passkeys as the browser and the server take
// them (forge 88l-5): the server's JSON has base64url where the browser has
// bytes. Browsers have parse…FromJSON of their own only since 2025.

export function bytesOf(text: string): Uint8Array<ArrayBuffer> {
  const raw = atob(text.replace(/-/g, '+').replace(/_/g, '/'))
  return Uint8Array.from(raw, (c) => c.charCodeAt(0))
}

export function textOf(bytes: ArrayBuffer | null | undefined): string | undefined {
  if (!bytes) return undefined
  let raw = ''
  for (const b of new Uint8Array(bytes)) raw += String.fromCharCode(b)
  return btoa(raw).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

interface Named { id: string }

// A question's options with bytes where the browser wants them
export function optionsOf(json: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = { ...json, challenge: bytesOf(json.challenge as string) }
  for (const list of ['excludeCredentials', 'allowCredentials']) {
    if (json[list]) out[list] = (json[list] as Named[]).map((c) => ({ ...c, id: bytesOf(c.id) }))
  }
  if (json.user) out.user = { ...(json.user as Named), id: bytesOf((json.user as Named).id) }
  return out
}
