import type { PagesDef } from './Rules.ts'
import type { Say } from './Words.ts'

// A dream or something read (forge 375 S16): sleeping in a blessed place, or
// after some dishes, brings one; the pages are the game's.

// The dream on a dark panel, a line at a time; click or a key goes on, and
// done() runs after the last
export function showDream(container: HTMLElement, scene: PagesDef, words: Say<'dream'>, done: () => void): HTMLDivElement {
  const el = document.createElement('div')
  el.dataset.dream = ''
  el.style.cssText =
    'position:absolute;inset:0;z-index:4;background:radial-gradient(ellipse at center,#1a2233 0%,#05070b 75%);color:#cfd8e6;display:flex;flex-direction:column;align-items:center;justify-content:center;padding:40px;font:16px/1.6 Georgia,serif;cursor:pointer;text-align:center'
  const title = document.createElement('div')
  title.style.cssText = 'font:italic 13px system-ui,sans-serif;letter-spacing:0.2em;text-transform:uppercase;color:#8fa3c0;margin-bottom:18px'
  title.textContent = scene.title
  const text = document.createElement('div')
  text.style.cssText = 'max-width:560px;min-height:5em;transition:opacity 0.6s'
  const more = document.createElement('div')
  more.style.cssText = 'font:12px system-ui,sans-serif;color:#6f7f99;margin-top:18px'
  el.append(title, text, more)
  let i = 0
  const show = () => {
    text.textContent = scene.lines[i]
    more.textContent = words(i < scene.lines.length - 1 ? 'on' : 'wake')
  }
  const next = () => {
    i++
    if (i >= scene.lines.length) {
      el.remove()
      window.removeEventListener('keydown', key)
      done()
      return
    }
    show()
  }
  const key = (e: KeyboardEvent) => {
    if (e.key === ' ' || e.key === 'Enter' || e.key === 'Escape') next()
  }
  el.addEventListener('click', next)
  window.addEventListener('keydown', key)
  show()
  container.appendChild(el)
  return el
}
