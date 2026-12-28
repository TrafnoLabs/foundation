// Who has a file open: its path as one token of a subject, which may hold
// only plain letters
export function presenceOf(file: string): string {
  let binary = ''
  for (const b of new TextEncoder().encode(file)) binary += String.fromCharCode(b)
  return `file.${btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')}`
}
