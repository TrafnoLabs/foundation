// An invitation's link (forge 88g, 79a-3): its token is after the #, so it
// reaches no log, and is kept in this tab while somebody signs in first.

const kept = 'axiom.invite'

export function inviteToken(): string {
  const token = location.hash.slice(1)
  if (token) return token
  return sessionStorage.getItem(kept) ?? ''
}

export const keepInvite = (token: string) => sessionStorage.setItem(kept, token)
export const forgetInvite = () => sessionStorage.removeItem(kept)

// A username to begin with, made of an address: usernames have no @
export function nameFrom(email = ''): string {
  const name = email.split('@')[0].toLowerCase().replace(/[^a-z0-9._-]+/g, '-').replace(/^[^a-z0-9]+|[^a-z0-9]+$/g, '').slice(0, 64)
  return name.length < 3 ? '' : name
}
