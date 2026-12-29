// Finding an anchor on the page (forge 170k-1): guides.resolve gives the
// element, its rectangle and whether it is visible; reveal scrolls or pans
// it into view. Layout anchors are found through the flexlayout model
// (data-layout-path is the node's path), graph anchors through the canvas
// marked data-guide="graph:<id>" (React Flow's node, handle and edge
// ids), and every other anchor is an element marked data-guide.

import { BorderNode, TabNode, TabSetNode, type Model, type Node } from 'flexlayout-react'
import { parseAnchor, zoneRect, type Anchor } from './anchors.ts'
import { layoutModel } from './layouts.ts'

export interface Rect {
  x: number
  y: number
  width: number
  height: number
}

export interface Resolved {
  anchor: string
  found: boolean
  element?: Element
  rect?: Rect
  visible: boolean
  // why it was not found
  reason?: string
}

// REVEAL is the event a canvas listens for to pan an anchor into view:
// detail {anchor, node?, edge?}.
export const REVEAL = 'guides:reveal'

// SHOW_ENTRY asks the main menu to open the sections an anchor of it is in:
// detail {anchor}. Every section starts closed (forge 89k).
export const SHOW_ENTRY = 'guides:showEntry'

const missing = (anchor: string, reason: string): Resolved => ({ anchor, found: false, visible: false, reason })

function rectOf(el: Element): Rect | undefined {
  let r = el.getBoundingClientRect()
  if (r.width === 0 && r.height === 0 && getComputedStyle(el).display === 'contents') {
    // a wrapper drawn as its children: their union
    const rs = [...el.children].map((c) => c.getBoundingClientRect()).filter((x) => x.width > 0 || x.height > 0)
    if (rs.length === 0) return undefined
    const x = Math.min(...rs.map((a) => a.left))
    const y = Math.min(...rs.map((a) => a.top))
    return { x, y, width: Math.max(...rs.map((a) => a.right)) - x, height: Math.max(...rs.map((a) => a.bottom)) - y }
  }
  if (r.width === 0 && r.height === 0) return undefined
  r = r as DOMRect
  return { x: r.left, y: r.top, width: r.width, height: r.height }
}

function isVisible(el: Element, r: Rect | undefined): boolean {
  if (!r || r.width <= 0 || r.height <= 0) return false
  const check = (el as HTMLElement).checkVisibility
  if (check && !check.call(el, { checkOpacity: true, checkVisibilityCSS: true }) && getComputedStyle(el).display !== 'contents') return false
  const vw = window.innerWidth
  const vh = window.innerHeight
  return r.x < vw && r.y < vh && r.x + r.width > 0 && r.y + r.height > 0
}

function found(anchor: string, el: Element, r = rectOf(el)): Resolved {
  return { anchor, found: true, element: el, rect: r, visible: isVisible(el, r) }
}

// The first visible element of a list, else the first
function best(anchor: string, els: Element[]): Resolved | undefined {
  const all = els.map((el) => found(anchor, el))
  // else one that is laid out (scrolled out of view, so reveal can scroll
  // to it) before one in a hidden tab (170k-8)
  const laidOut = (r: Resolved) => !!r.element && (r.element as HTMLElement).getClientRects().length > 0
  return all.find((r) => r.visible) ?? all.find(laidOut) ?? all[0]
}

// byPath finds a node's element by its path, in its own layout only: a
// nested layout's elements have paths of their own like the outer one's.
function byPath(model: Model, path: string): Element | undefined {
  const root = model.getRootRow()?.getLayoutRef()
  const layoutOf = (el: Element) => el.closest('.flexlayout__layout')
  const ours = root ? (root.classList.contains('flexlayout__layout') ? root : layoutOf(root)) : undefined
  for (const el of (root?.ownerDocument ?? document).querySelectorAll(`[data-layout-path="${CSS.escape(path)}"]`)) {
    if (!ours || layoutOf(el) === ours) return el
  }
  return undefined
}

// A tab's path names its content (…/t<n>); its button is …/tb<n>
const buttonPath = (path: string) => path.replace(/\/t(\d+)$/, '/tb$1')

function tabsets(model: Model): TabSetNode[] {
  const out: TabSetNode[] = []
  model.visitNodes((n) => {
    if (n instanceof TabSetNode) out.push(n)
  })
  return out
}

// findTabset: active, a tabset's id, or the kind of its selected tab (else of any tab in it)
export function findTabset(model: Model, ref: string): TabSetNode | undefined {
  if (ref === 'active') return model.getActiveTabset() ?? tabsets(model)[0]
  const all = tabsets(model)
  return (
    all.find((t) => t.getId() === ref) ??
    all.find((t) => t.getSelectedNode()?.getComponent() === ref) ??
    all.find((t) => t.getChildren().some((c) => c instanceof TabNode && c.getComponent() === ref))
  )
}

const objectIdOf = (t: TabNode): string | undefined => (t.getConfig() as { object?: { id?: string } } | undefined)?.object?.id

export function findTab(model: Model, kind: string, object?: string): TabNode | undefined {
  let hit: TabNode | undefined
  let whole: TabNode | undefined
  model.visitNodes((n) => {
    if (hit || !(n instanceof TabNode)) return
    const c = n.getComponent()
    if (c === kind && (!object || objectIdOf(n) === object)) hit = n
    else if (!object && !whole && n.getId() === kind) whole = n
  })
  return hit ?? whole
}

function resolveLayout(anchor: string, a: Extract<Anchor, { layout: string }>): Resolved {
  const model = layoutModel(a.layout)
  if (!model) return missing(anchor, `the layout ${a.layout} is not shown`)
  if (a.kind === 'tab') {
    const t = findTab(model, a.tab, a.object)
    if (!t) return missing(anchor, `no ${a.tab} tab is open`)
    const el = byPath(model, buttonPath(t.getPath())) ?? byPath(model, t.getPath())
    return el ? found(anchor, el) : missing(anchor, `the ${a.tab} tab is not drawn`)
  }
  if (a.kind === 'border') {
    let target: Node | undefined
    model.visitNodes((n) => {
      if (target) return
      if (n instanceof BorderNode && n.getLocation().getName() === a.border) target = n
      if (n instanceof TabNode && n.getParent() instanceof BorderNode && (n.getId() === `border:${a.border}` || n.getId() === a.border)) target = n
    })
    if (!target) return missing(anchor, `there is no border ${a.border}`)
    const el = byPath(model, buttonPath(target.getPath())) ?? byPath(model, target.getPath())
    return el ? found(anchor, el) : missing(anchor, `the border ${a.border} is not drawn`)
  }
  const ts = findTabset(model, a.tabset)
  if (!ts) return missing(anchor, `no tabset holds ${a.tabset}`)
  const el = byPath(model, ts.getPath())
  if (!el) return missing(anchor, `the tabset ${a.tabset} is not drawn`)
  switch (a.kind) {
    case 'tabset':
      return found(anchor, el)
    case 'dock': {
      const r = rectOf(el)
      if (!r) return missing(anchor, `the tabset ${a.tabset} has no size`)
      const z = zoneRect(r, a.side)
      return { anchor, found: true, element: el, rect: z, visible: isVisible(el, z) }
    }
    case 'maximize': {
      const b = byPath(model, ts.getPath() + '/button/max')
      return b ? found(anchor, b) : missing(anchor, `the tabset ${a.tabset} has no maximize button`)
    }
    case 'splitter': {
      const parent = ts.getParent()
      if (!parent) return missing(anchor, `the tabset ${a.tabset} has no row`)
      const i = parent.getChildren().indexOf(ts)
      const before = a.side === 'left' || a.side === 'top'
      const at = before ? i - 1 : i
      const s = at < 0 ? undefined : byPath(model, `${parent.getPath()}/s${at}`)
      return s ? found(anchor, s) : missing(anchor, `the tabset ${a.tabset} has no splitter on its ${a.side}`)
    }
  }
}

function resolveGraph(anchor: string, a: Extract<Anchor, { graph: string }>): Resolved {
  // graph:* is any open graph (a guide's learner makes their own, 170k-8)
  const canvases = a.graph === '*' ? [...document.querySelectorAll('[data-guide^="graph:"]')] : [...document.querySelectorAll(`[data-guide="${CSS.escape(`graph:${a.graph}`)}"]`)]
  if (canvases.length === 0) return missing(anchor, a.graph === '*' ? 'no graph is open' : `the graph ${a.graph} is not open`)
  const els: Element[] = []
  for (const c of canvases) {
    if (a.kind === 'edge') {
      // marked data-guide-edge, or a React Flow edge whose id is <from>.<pin>><to>.<pin>
      const e =
        c.querySelector(`[data-guide-edge="${CSS.escape(`${a.from}->${a.to}`)}"]`) ??
        [...c.querySelectorAll('.react-flow__edge[data-id]')].find((x) => {
          const [l, r] = (x.getAttribute('data-id') ?? '').split('>')
          return l?.startsWith(`${a.from}.`) && r?.startsWith(`${a.to}.`)
        })
      if (e) els.push(e)
      continue
    }
    // node:~<type> is the newest node of that type (ids a learner's
    // palette makes are new each time, 170k-8)
    const node = a.node.startsWith('~')
      ? [...c.querySelectorAll(`[data-guide-type="${CSS.escape(a.node.slice(1))}"]`)].map((x) => x.closest('.react-flow__node')).filter((x) => !!x).pop()
      : c.querySelector(`.react-flow__node[data-id="${CSS.escape(a.node)}"]`)
    if (!node) continue
    if (!a.pin) {
      els.push(node)
      continue
    }
    const pin =
      node.querySelector(`[data-guide-pin="${CSS.escape(`${a.pin.dir}:${a.pin.id}`)}"]`) ??
      node.querySelector(`.react-flow__handle.${a.pin.dir === 'in' ? 'target' : 'source'}[data-handleid="${CSS.escape(a.pin.id)}"]`)
    if (pin) els.push(pin)
  }
  return best(anchor, els) ?? missing(anchor, a.kind === 'edge' ? `the graph has no edge ${a.from} to ${a.to}` : `the graph has no ${a.pin ? `pin ${a.pin.id} on ` : ''}node ${a.node}`)
}

// resolve finds an anchor on the page now.
export function resolve(anchor: string): Resolved {
  let a: Anchor
  try {
    a = parseAnchor(anchor)
  } catch (err) {
    return missing(anchor, (err as Error).message)
  }
  if (a.kind === 'node' || a.kind === 'edge') return resolveGraph(anchor, a)
  if (a.kind === 'mark') {
    const els = [...document.querySelectorAll(`[data-guide="${CSS.escape(a.name)}"]`)]
    return best(anchor, els) ?? missing(anchor, `nothing on the page is ${a.name}`)
  }
  return resolveLayout(anchor, a)
}

// reveal brings an anchor into view: scrolls its element, and asks the
// canvas holding a graph anchor to pan to it. It gives the anchor as
// resolved afterwards.
export function reveal(anchor: string): Resolved {
  const r = resolve(anchor)
  if (!r.found || !r.element) return r
  let a: Anchor | undefined
  try {
    a = parseAnchor(anchor)
  } catch {
    a = undefined
  }
  if (a && (a.kind === 'node' || a.kind === 'edge')) {
    const canvas = r.element.closest(a.graph === '*' ? '[data-guide^="graph:"]' : `[data-guide="${CSS.escape(`graph:${a.graph}`)}"]`)
    // the node's own id, also for node:~<type>
    const node = a.kind === 'node' ? (r.element.closest('.react-flow__node')?.getAttribute('data-id') ?? a.node) : a.to
    canvas?.dispatchEvent(new CustomEvent(REVEAL, { detail: { anchor, node } }))
  } else if (!r.visible) {
    const el = r.element.closest('[style*="display: contents"]') ? r.element.firstElementChild ?? r.element : r.element
    el.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }
  return resolve(anchor)
}

// list names every anchor the page has now: marks, the open tabs, their
// tabsets with their dock zones, and the borders; for Record steps and the
// guide check's catalog.
export function list(): string[] {
  const out = new Set<string>()
  for (const el of document.querySelectorAll('[data-guide]')) {
    const g = el.getAttribute('data-guide')
    if (g) out.add(g)
  }
  const model = layoutModel()
  if (model) {
    model.visitNodes((n) => {
      if (n instanceof TabNode && n.getParent() instanceof TabSetNode && n.getComponent()) out.add(`tab:${n.getComponent()}`)
      if (n instanceof TabNode && n.getParent() instanceof BorderNode) out.add(`border:${n.getId().replace(/^border:/, '')}`)
      if (n instanceof TabSetNode) {
        const ref = n.getSelectedNode()?.getComponent() ?? n.getId()
        out.add(`tabset:${ref}`)
        for (const side of ['left', 'right', 'top', 'bottom', 'center']) out.add(`dock:${ref}:${side}`)
        out.add(`maximize:${ref}`)
      }
    })
  }
  return [...out].sort()
}
