import { ACTIONS, actionIds, codeOf, CONTEXTS, type ActionId, type ContextId, type KeyAction, type Keys, keyName, MOST_KEYS, readKeyboard, takes } from './Keys.ts'

// The page where a player changes the keys: every action by its context, with
// up to two keys each. Pressing one waits for the key it is to be. A key
// that something else in the same context had is taken from it, and the page
// says so, so that none does two things at once.

const FONT = 'font:14px Georgia,serif;color:#eadfc8'
const BUTTON = 'min-width:84px;min-height:32px;padding:4px 10px;border:1px solid #6b5a43;border-radius:4px;background:#2a231b;cursor:pointer;' + FONT

export class KeysPage {
  private readonly container: HTMLElement
  private readonly keys: Keys
  private readonly closed: () => void
  private el: HTMLDivElement | null = null
  private note: HTMLDivElement | null = null
  private waits: { id: ActionId; place: number } | null = null
  private before: Element | null = null

  constructor(container: HTMLElement, keys: Keys, closed: () => void = () => {}) {
    this.container = container
    this.keys = keys
    this.closed = closed
  }

  get shown(): boolean {
    return !!this.el
  }

  toggle(): void {
    if (this.el) this.close()
    else this.open()
  }

  open(): void {
    if (this.el) return
    this.before = document.activeElement
    const el = (this.el = document.createElement('div'))
    el.dataset.keys = ''
    el.setAttribute('role', 'dialog')
    el.setAttribute('aria-label', 'Keys')
    el.style.cssText =
      'position:absolute;inset:16px;margin:auto;max-width:620px;max-height:720px;z-index:5;display:flex;flex-direction:column;border:1px solid #6b5a43;border-radius:6px;' +
      `background:rgba(16,14,12,0.96);box-shadow:0 4px 24px rgba(0,0,0,0.6);${FONT}`
    window.addEventListener('keydown', this.onKey, true)
    el.addEventListener('pointerdown', this.onPointer, true)
    this.container.append(el)
    this.draw()
    el.querySelector<HTMLElement>('[data-keys-close]')?.focus({ preventScroll: true })
    void readKeyboard().then(() => this.draw())
  }

  close(): void {
    if (!this.el) return
    window.removeEventListener('keydown', this.onKey, true)
    this.el.remove()
    this.el = this.note = this.waits = null
    if (this.before instanceof HTMLElement) this.before.focus({ preventScroll: true })
    this.closed()
  }

  // Drawn again, as when the keys were changed in another window
  draw(say = this.note?.textContent ?? ''): void {
    const el = this.el
    if (!el) return
    const at = el.querySelector('[data-keys-list]')?.scrollTop ?? 0
    const on = (document.activeElement as HTMLElement | null)?.dataset.key
    const head = document.createElement('div')
    head.style.cssText = 'display:flex;align-items:center;gap:8px;padding:10px 14px;border-bottom:1px solid #6b5a43'
    const title = document.createElement('div')
    title.textContent = 'Keys'
    title.style.cssText = 'flex:1;font-size:18px'
    const all = this.button('All as they came', () => {
      this.keys.reset()
      this.draw('Every key is as it came.')
    })
    all.dataset.keysReset = ''
    const close = this.button('✕', () => this.close())
    close.dataset.keysClose = ''
    close.style.minWidth = '36px'
    close.setAttribute('aria-label', 'Close')
    head.append(title, all, close)
    const list = document.createElement('div')
    list.dataset.keysList = ''
    list.style.cssText = 'flex:1;overflow-y:auto;padding:4px 14px 10px'
    for (const c of Object.keys(CONTEXTS) as ContextId[]) {
      const h = document.createElement('div')
      h.textContent = CONTEXTS[c].title
      h.style.cssText = 'margin:12px 0 4px;color:#c9b48c;font-style:italic'
      list.append(h, ...actionIds.filter((id) => ACTIONS[id].in === c).map((id) => this.row(id)))
    }
    const note = (this.note = document.createElement('div'))
    note.setAttribute('role', 'status')
    note.dataset.keysNote = ''
    note.style.cssText = 'padding:8px 14px;border-top:1px solid #6b5a43;min-height:20px;font-size:13px;color:#ffd0b0'
    note.textContent = this.waits ? `Press the key for “${ACTIONS[this.waits.id].title}” · Esc to leave it · Backspace for none` : say
    el.replaceChildren(head, list, note)
    list.scrollTop = at
    if (on) el.querySelector<HTMLElement>(`[data-key="${on}"]`)?.focus({ preventScroll: true })
  }

  private row(id: ActionId): HTMLElement {
    const a: KeyAction = ACTIONS[id]
    const row = document.createElement('div')
    row.dataset.keyAction = id
    row.style.cssText = 'display:flex;flex-wrap:wrap;align-items:center;gap:6px;padding:3px 0'
    const title = document.createElement('div')
    title.textContent = a.title
    title.style.cssText = 'flex:1 1 180px'
    row.append(title)
    const has = this.keys.of(id)
    for (let i = 0; i < MOST_KEYS; i++) {
      const waits = this.waits?.id === id && this.waits.place === i
      const b = this.button(waits ? '…' : has[i] ? keyName(has[i]) : '—', () => {
        this.waits = { id, place: i }
        this.draw()
      })
      b.dataset.key = `${id}.${i}`
      b.setAttribute('aria-label', `${a.title}, ${i ? 'second' : 'first'} key: ${has[i] ? keyName(has[i]) : 'none'}`)
      if (waits) b.style.borderColor = '#ffd54f'
      row.append(b)
    }
    const back = this.button('↺', () => {
      this.keys.reset(id)
      this.draw(`“${a.title}” is as it came.`)
    })
    back.style.minWidth = '36px'
    back.title = 'As it came'
    back.setAttribute('aria-label', `${a.title}: as it came`)
    back.style.visibility = this.keys.mine[id] ? 'visible' : 'hidden'
    row.append(back)
    return row
  }

  private button(text: string, press: () => void): HTMLButtonElement {
    const b = document.createElement('button')
    b.type = 'button'
    b.textContent = text
    b.style.cssText = BUTTON
    b.addEventListener('click', press)
    return b
  }

  private take(code: string | null): void {
    const { id, place } = this.waits!
    if (code !== null && !takes(code)) {
      if (this.note) this.note.textContent = `${keyName(code)} cannot be used. Press another key, or Esc to leave it.`
      return
    }
    this.waits = null
    const from = this.keys.give(id, place, code)
    this.draw(code === null ? `“${ACTIONS[id].title}” has a key less.` : from ? `${keyName(code)} was for “${ACTIONS[from].title}”, which has it no more.` : '')
  }

  // While it is open no key does anything else in the game
  private readonly onKey = (e: KeyboardEvent) => {
    if (this.waits) {
      e.preventDefault()
      e.stopImmediatePropagation()
      if (e.repeat) return
      if (e.key === 'Escape') {
        this.waits = null
        this.draw('')
      } else this.take(e.key === 'Backspace' ? null : codeOf(e))
      return
    }
    if (e.key === 'Escape' || (this.keys.of('keys').includes(codeOf(e)) && !e.ctrlKey && !e.metaKey && !e.altKey)) {
      e.preventDefault()
      e.stopImmediatePropagation()
      this.close()
    } else if (!['Tab', 'Enter', ' '].includes(e.key)) e.stopImmediatePropagation()
  }

  // The mouse's other buttons are keys too
  private readonly onPointer = (e: PointerEvent) => {
    if (!this.waits || e.button === 0) return
    e.preventDefault()
    e.stopPropagation()
    this.take(`Mouse${e.button}`)
  }
}

// What opens the page with the mouse
export class KeysButton {
  private readonly el = document.createElement('button')

  constructor(container: HTMLElement, press: () => void) {
    const { el } = this
    el.type = 'button'
    el.textContent = 'Keys'
    el.dataset.keysButton = ''
    el.style.cssText = `position:absolute;right:10px;bottom:48px;z-index:2;display:none;min-height:44px;padding:6px 12px;border:1px solid #6b5a43;border-radius:6px;background:rgba(16,14,12,0.85);cursor:pointer;${FONT};font-size:13px`
    el.addEventListener('click', press)
    container.append(el)
  }

  show(on: boolean): void {
    this.el.style.display = on ? 'block' : 'none'
  }

  dispose(): void {
    this.el.remove()
  }
}
