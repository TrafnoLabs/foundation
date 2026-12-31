// A page left open over a deploy still runs the build it was opened with, and
// that build's files are gone: whatever it loads for the first time then fails
// (forge 099-050). So the page asks now and then which build is served, most
// eagerly after its live connection was lost and found, which every deploy does
// (forge 23d-8), and shows a bar with a Reload button when it is another one.
// Nothing reloads by itself, since something half-written may be on the page.
//
// Plain DOM on purpose: a failed part may have taken React's tree with it.

// entryOf is the script a build's index.html starts with, whose name changes
// with every build
export function entryOf(html: string): string {
  const tag = /<script\b[^>]*\btype=["']module["'][^>]*>/i.exec(html)?.[0] ?? ''
  return /\bsrc=["']([^"']+)["']/i.exec(tag)?.[1] ?? ''
}

// replaced says whether the served page is another build than the open one
export function replaced(open: string, served: string): boolean {
  const now = entryOf(served)
  return now !== '' && open !== '' && now !== open
}

// notLoaded says whether an error is a file of the page that did not load,
// in the words of Chrome, Firefox and Safari
export function notLoaded(message: string): boolean {
  return /dynamically imported module|importing a module script failed|unable to preload/i.test(message)
}

// versionOf is the version a build's index.html names (common's vite.ts), empty
// for one built outside a release. Only for the person to read: what says that
// a page is out of date is entryOf, as a version may leave the pages unchanged.
export function versionOf(html: string): string {
  const tag = /<meta\b[^>]*\bname=["']axiom-version["'][^>]*>/i.exec(html)?.[0] ?? ''
  return /\bcontent=["']([^"']*)["']/i.exec(tag)?.[1] ?? ''
}

// textOf is the bar's sentence; failed is when a part of the page is missing
export function textOf(version: string, failed: boolean): string {
  const now = version ? `Axiom has been updated to version ${version}.` : 'Axiom has been updated.'
  return failed
    ? `${now} Part of this page could not load without a reload. Save or copy anything unfinished first.`
    : `${now} Reload this page to use the new version. Save anything unfinished first.`
}

const minute = 60_000
// A deploy replaces the server some minutes before the web pages, so a page
// goes on asking for a while after its connection returned
const followFor = 20 * minute
const quietEvery = 15 * minute
const laterFor = 60 * minute

// due says whether to ask again, given when the page last asked, when its
// connection last returned and until when the person put the bar off
export function due(now: number, asked: number, returned: number, later: number): boolean {
  if (now < later) return false
  return now - asked >= (now - returned < followFor ? minute : quietEvery)
}

// What watchBuild needs of the live connection
interface Connection {
  onReopen(listener: () => void): () => void
}

const openEntry = () => document.querySelector<HTMLScriptElement>('script[type="module"][src]')?.getAttribute('src') ?? ''

// served is the page as the server has it now, past every cache, a service
// worker's too, which keeps '/' by its whole address; '' when it did not answer
function served(): Promise<string> {
  return fetch(`/?build=${Date.now()}`, { cache: 'no-store', headers: { Accept: 'text/html' } })
    .then((r) => (r.ok ? r.text() : ''))
    .catch(() => '')
}

// newerBuild asks once whether the server has another build than the open
// page's, and gives its version ('' when it names none), for About (forge 89m)
export async function newerBuild(): Promise<string | undefined> {
  const html = await served()
  return replaced(openEntry(), html) ? versionOf(html) : undefined
}

let bar: HTMLElement | undefined

function showBar(text: string, failed: boolean, onLater: () => void) {
  bar?.remove()
  const el = document.createElement('div')
  bar = el
  el.setAttribute('role', failed ? 'alert' : 'status')
  el.style.cssText =
    'position:fixed;top:8px;left:0;right:0;margin:0 auto;width:fit-content;z-index:2000;display:flex;flex-wrap:wrap;justify-content:flex-end;gap:8px;align-items:center;box-sizing:border-box;' +
    'max-width:calc(100vw - 16px);padding:8px 8px 8px 16px;border-radius:4px;background:#0277bd;color:#fff;font:14px/1.4 Roboto,system-ui,sans-serif;box-shadow:0 4px 16px rgba(0,0,0,.4)'
  const words = document.createElement('span')
  words.style.cssText = 'flex:1 1 240px'
  words.textContent = text
  const button = (label: string, border: string, press: () => void) => {
    const b = document.createElement('button')
    b.type = 'button'
    b.textContent = label
    b.style.cssText = `min-height:44px;padding:0 16px;border:1px solid ${border};border-radius:4px;background:transparent;color:inherit;font:inherit;font-weight:500;cursor:pointer`
    b.onclick = press
    return b
  }
  const later = button('Later', 'transparent', () => {
    el.remove()
    bar = undefined
    onLater()
  })
  // Side by side, also where a phone puts them under the words
  const buttons = document.createElement('span')
  buttons.style.cssText = 'display:flex;gap:8px'
  buttons.append(later, button('Reload', '#fff', () => window.location.reload()))
  el.append(words, buttons)
  document.body.append(el)
}

// watchBuild shows the bar when the server has another build than the page's,
// or when a file is missing because of one. Called once, by an app's entry.
export function watchBuild(connection: Connection) {
  const open = openEntry()
  let asked = Date.now()
  let returned = -Infinity
  let later = -Infinity
  let asking = false
  let missing = false

  const ask = () => {
    if (asking) return
    asking = true
    asked = Date.now()
    // No answer is no news
    served()
      .then((html) => {
        if (replaced(open, html)) {
          showBar(textOf(versionOf(html), missing), missing, () => {
            later = Date.now() + laterFor
          })
        }
      })
      .catch(() => undefined)
      .finally(() => {
        asking = false
      })
  }
  // A hidden page asks once it is looked at
  const askIfDue = () => {
    if (!bar && document.visibilityState === 'visible' && due(Date.now(), asked, returned, later)) ask()
  }

  window.addEventListener('vite:preloadError', () => {
    if (missing && bar) return
    missing = true
    ask()
  })
  connection.onReopen(() => {
    returned = Date.now()
    askIfDue()
  })
  document.addEventListener('visibilitychange', () => {
    // Back at the page after a while, a phone's most of all
    if (document.visibilityState === 'visible' && !bar && Date.now() >= later && Date.now() - asked >= minute) ask()
  })
  setInterval(askIfDue, minute)
}
