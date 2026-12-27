// A message file's path under the API (forge 68v), apart so it is tested
// without a browser. A member's tab naming no tenant means their own.
export function filePath(guest: boolean, tenant: string | undefined, ...parts: string[]): string {
  return [guest ? '/guest/files' : '/nexus/files', tenant || 'own', ...parts].map((x, i) => (i === 0 ? x : encodeURIComponent(x))).join('/')
}

// Where an EPUB file of a message is read (forge 81n-1).
export function readPath(guest: boolean, tenant: string | undefined, message: string, file: string): string {
  return filePath(guest, tenant, message, file).replace('/files/', '/read/')
}
