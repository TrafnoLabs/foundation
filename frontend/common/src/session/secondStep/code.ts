// What a person types as a code (forge 88l-3).

// The digits of an authenticator app's code, however it was pasted
export const digitsOf = (typed: string) => typed.replace(/\D/g, '').slice(0, 6)

// A key in groups of four, to read and type
export const grouped = (key: string) => key.match(/.{1,4}/g)?.join(' ') ?? ''

// What the file and the print-out of recovery codes say
export function codesText(codes: string[], site: string, username: string): string {
  return `Recovery codes for ${username} at ${site}\n\nEach signs you in once, with your password, when you do not have your authenticator app or passkey.\n\n${codes.join('\n')}\n`
}

// Why a sign-in begins again at the password
export const tooLong = 'That took too long, or too many codes were wrong. Give your password again.'
