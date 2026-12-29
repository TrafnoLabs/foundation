import type { LinkDef, Note } from './Rules.ts'
import type { Say } from './Words.ts'

// The clue journal: people, places and evidence, shown as
// the player's own notes. Two that belong together can be linked to draw a
// conclusion, which may open the next step.

// What two notes put together tell, its {day} filled in
export type Conclusion = Pick<LinkDef, 'id' | 'step' | 'text'>

// The notes' page: entries to click two at a time, and what they concluded
export class JournalScene {
  readonly el: HTMLDivElement
  private picked: string | null = null
  private readonly said: HTMLDivElement
  private readonly rows = new Map<string, HTMLDivElement>()
  private readonly link: (a: string, b: string) => Conclusion | null
  private readonly words: Say<'notes'>
  private readonly onConclude: (c: Conclusion) => void

  constructor(container: HTMLElement, entries: readonly Note[], concluded: readonly Conclusion[], link: (a: string, b: string) => Conclusion | null, words: Say<'notes'>, onConclude: (c: Conclusion) => void, named: (text: string) => Node | string = (t) => t) {
    this.link = link
    this.words = words
    this.onConclude = onConclude
    this.el = document.createElement('div')
    this.el.dataset.journal = ''
    this.el.style.cssText =
      'position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);width:min(480px,calc(100% - 32px));max-height:calc(100% - 40px);overflow-y:auto;padding:16px 18px;border-radius:6px;' +
      'background:#efe3c8;color:#3a2a18;font:13px Georgia,serif;box-shadow:0 8px 30px rgba(0,0,0,.6);z-index:4;box-sizing:border-box'
    const h = document.createElement('div')
    h.style.cssText = 'font:600 17px Georgia,serif;margin-bottom:2px'
    h.textContent = words('title')
    const sub = document.createElement('div')
    sub.style.cssText = 'font-style:italic;opacity:0.75;margin-bottom:10px'
    sub.textContent = words('about')
    this.el.append(h, sub)
    for (const kind of ['person', 'place', 'evidence'] as const) {
      const list = entries.filter((e) => e.kind === kind)
      if (!list.length) continue
      const k = document.createElement('div')
      k.style.cssText = 'font:11px system-ui,sans-serif;letter-spacing:0.08em;text-transform:uppercase;opacity:0.6;margin:8px 0 4px'
      k.textContent = words(kind)
      this.el.append(k)
      for (const e of list) {
        const row = document.createElement('div')
        row.dataset.note = e.id
        row.style.cssText = 'padding:5px 8px;margin:3px 0;border-radius:4px;cursor:pointer;border:1px solid rgba(58,42,24,0.25)'
        const t = document.createElement('b')
        t.textContent = e.title
        row.append(t, ' · ', named(e.text))
        row.addEventListener('click', () => this.pick(e.id))
        this.rows.set(e.id, row)
        this.el.append(row)
      }
    }
    this.said = document.createElement('div')
    this.said.dataset.concluded = ''
    this.said.style.cssText = 'margin-top:12px;line-height:1.45'
    this.el.append(this.said)
    for (const c of concluded) this.write(c)
    container.appendChild(this.el)
  }

  // Picks a note; the second pick links the two
  pick(id: string): Conclusion | null {
    if (!this.picked) {
      this.picked = id
      this.rows.get(id)!.style.background = 'rgba(176,138,74,0.35)'
      return null
    }
    const first = this.picked
    this.picked = null
    for (const r of this.rows.values()) r.style.background = ''
    if (first === id) return null
    const c = this.link(first, id)
    if (!c) {
      this.flash(this.words('apart'))
      return null
    }
    if (![...this.said.children].some((x) => (x as HTMLElement).dataset.conclusion === c.id)) {
      this.write(c)
      this.onConclude(c)
    }
    return c
  }

  private write(c: Conclusion): void {
    const p = document.createElement('div')
    p.dataset.conclusion = c.id
    p.style.cssText = 'padding:6px 8px;margin:4px 0;border-left:3px solid #8a5a2a;font-style:italic'
    p.textContent = this.words('so', { text: c.text })
    this.said.append(p)
  }

  private flash(text: string): void {
    const p = document.createElement('div')
    p.style.cssText = 'opacity:0.7;font-style:italic'
    p.textContent = text
    this.said.append(p)
    setTimeout(() => p.remove(), 2500)
  }
}
