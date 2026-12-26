import type { Herb } from './Package.ts'
import type { Say } from './Words.ts'

// The herbal (S7): the herbs gathered, with what each is for. Pure DOM.
export function showHerbal(container: HTMLElement, items: Readonly<Record<string, number>>, herbs: readonly Herb[], words: Say<'herbal'>): HTMLDivElement {
  const el = document.createElement('div')
  el.dataset.herbal = ''
  el.style.cssText =
    'position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);z-index:4;width:min(420px,calc(100% - 32px));padding:16px 18px;border-radius:8px;cursor:pointer;' +
    'background:#efe4c9;border:1px solid #8a6d43;box-shadow:0 6px 30px rgba(0,0,0,0.6);font:14px Georgia,serif;color:#3b2c1a'
  const h = document.createElement('div')
  h.style.cssText = 'font:600 17px Georgia,serif;margin-bottom:8px'
  h.textContent = words('title')
  el.append(h)
  for (const herb of herbs) {
    const n = items[herb.id] ?? 0
    const row = document.createElement('div')
    row.dataset.herb = herb.id
    row.style.cssText = `margin:6px 0;opacity:${n ? 1 : 0.45}`
    const t = document.createElement('div')
    t.style.cssText = 'font-weight:600'
    t.textContent = words(n ? 'held' : 'missing', { herb: herb.title, held: n })
    const d = document.createElement('div')
    d.style.cssText = 'font-style:italic;line-height:1.35'
    d.textContent = n ? herb.note : words('unknown')
    row.append(t, d)
    el.append(row)
  }
  const foot = document.createElement('div')
  foot.style.cssText = 'margin-top:10px;font:11px system-ui,sans-serif;opacity:0.6'
  foot.textContent = words('close')
  el.append(foot)
  el.addEventListener('click', () => el.remove())
  container.appendChild(el)
  return el
}
