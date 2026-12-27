// The documentation's guides of applications that are not installed, which
// are left out until every guide is asked for (forge 170j-12). A guide is a
// page of the documentation and the folder beside it: crm.md and crm/. The
// server's side is volumeservice/Guides.go.

// Of the guides left out (their paths from the knowledge base root), those in
// the Volume at folder, by their path in it
export function guidesIn(left: readonly string[], folder: readonly string[]): string[] {
  const at = `${folder.join('/')}/`
  return left.filter((g) => g.startsWith(at)).map((g) => g.slice(at.length))
}

// Whether a path in the Volume, with or without .md, is one of the guides' pages
export function inGuide(guides: readonly string[], path: string): boolean {
  const page = path.replace(/\.md$/, '')
  return guides.some((g) => page === g || page.startsWith(`${g}/`))
}

const listed = /^\s*[-*] \[[^\]]*\]\((?:\.\/)?([^)#\s]+)/

// The lines (from 1) of an index page that lead to one of the guides: its
// list items (WithoutGuides on the server)
export function guideLines(lines: Iterable<string>, guides: readonly string[]): number[] {
  const out: number[] = []
  if (guides.length === 0) return out
  let n = 0
  for (const line of lines) {
    n++
    const to = listed.exec(line)?.[1]
    if (to && inGuide(guides, to)) out.push(n)
  }
  return out
}
