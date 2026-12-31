// What About says of this build (forge 89m). The version and the time it was
// built are in the page's head, written by common's vite.ts in a release; a
// build made any other way has neither.

import { releaseOf } from '../workspace/menuModel.ts'

type Page = Parameters<typeof releaseOf>[0]

export interface Build {
  version: string // '' outside a release
  built?: Date
}

export function buildOf(doc: Page): Build {
  const built = new Date(doc.querySelector('meta[name="axiom-built"]')?.getAttribute('content') ?? '')
  return { version: releaseOf(doc), built: Number.isNaN(built.getTime()) ? undefined : built }
}

export const developer = { name: 'Trafno Labs', href: 'https://www.trafnoai.com/', site: 'trafnoai.com' }

// Where About leads besides the developer's own site
export const links: { label: string; href: string }[] = [{ label: 'Documentation', href: 'https://www.trafnoai.com/axiom/docs/' }]

export function versionText(build: Build): string {
  return build.version || 'Development version'
}

// The year the build was made, not today's
export function copyright(build: Build, today: Date): string {
  return `© ${(build.built ?? today).getFullYear()} ${developer.name}`
}

// What Copy details puts on the clipboard, for a message about a problem.
// Nothing in it says who the person is or which business they work in.
export function details(build: Build, server: string, browser: string): string {
  return [
    `Axiom: ${versionText(build)}`,
    ...(build.built ? [`Released: ${build.built.toISOString()}`] : []),
    `Server: ${server}`,
    `Browser: ${browser}`,
  ].join('\n')
}
