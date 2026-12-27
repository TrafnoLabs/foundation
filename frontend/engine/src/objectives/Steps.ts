import { wordsOf, type Say } from '../story/Words.ts'

// Steps a player is led through, those of a story or the goals of a world
export interface Step {
  id: string
  title: string
  how: string
  done: boolean
}

// A step counts once any later one is done, so a list only moves forward
export function inOrder(steps: readonly Step[]): Step[] {
  const last = steps.findLastIndex((s) => s.done)
  return steps.map((s, i) => (i < last ? { ...s, done: true } : s))
}

// The steps with the current one opened, under their title. Pure DOM; the
// viewport owns it. J shows or hides it.
export class StepsPanel {
  private readonly el: HTMLDivElement
  private last = ''
  shown = true

  private readonly say: Say<'goals'>

  // top: how far down the view it sits
  constructor(container: HTMLElement, top = 12, say: Say<'goals'> = wordsOf('goals')) {
    this.say = say
    this.el = document.createElement('div')
    this.el.dataset.steps = ''
    this.el.style.cssText =
      `position:absolute;right:12px;top:${top}px;` +
      'z-index:3;width:270px;padding:8px 10px;border-radius:6px;pointer-events:none;' +
      'background:rgba(14,16,22,0.78);border:1px solid #39424f;font:12px system-ui,sans-serif;color:#e4e9f2;display:none'
    container.appendChild(this.el)
  }

  show(title: string, steps: readonly Step[], visible: boolean): void {
    const on = visible && this.shown && steps.length > 0
    const key = JSON.stringify([on, title, steps])
    if (key === this.last) return
    this.last = key
    this.el.style.display = on ? 'block' : 'none'
    if (!on) return
    this.el.replaceChildren()
    const h = document.createElement('div')
    const count = steps.filter((s) => s.done).length
    h.style.cssText = 'font:600 13px system-ui,sans-serif;margin-bottom:4px'
    h.textContent = this.say(count === steps.length ? 'done' : 'count', { title, done: count, steps: steps.length })
    this.el.append(h)
    const current = steps.find((s) => !s.done)
    for (const s of steps) {
      const row = document.createElement('div')
      row.dataset.step = s.id
      row.dataset.done = String(s.done)
      row.style.cssText = `padding:1px 0;opacity:${s.done ? 0.55 : s === current ? 1 : 0.75}`
      row.textContent = `${s.done ? '✓' : s === current ? '▸' : '○'} ${s.title}`
      this.el.append(row)
      if (s === current) {
        const how = document.createElement('div')
        how.style.cssText = 'padding:0 0 3px 14px;opacity:0.85;font-style:italic'
        how.textContent = s.how
        this.el.append(how)
      }
    }
    const foot = document.createElement('div')
    foot.style.cssText = 'margin-top:4px;opacity:0.6'
    foot.textContent = this.say('foot')
    this.el.append(foot)
  }

  dispose(): void {
    this.el.remove()
  }
}
