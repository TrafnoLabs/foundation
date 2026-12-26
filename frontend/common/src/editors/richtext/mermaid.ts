// Mermaid diagrams in the rich-text editor (forge 35f-2): a code block
// whose language is mermaid shows its diagram below it, drawn in the
// browser by mermaid (MIT, loaded on first use) with strict security, so
// a diagram's text cannot run script. The text stays the document's: the
// diagram is a decoration, never saved.

import { Extension } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import type { Node as PmNode } from '@tiptap/pm/model'
import { mix } from '../../theme/color.ts'
import { complete } from '../../theme/derive.ts'
import { fontFamily } from '../../theme/fonts.ts'
import { onPainted, paintedLook } from '../../theme/painted.ts'

export const isMermaid = (language: unknown): boolean => typeof language === 'string' && language.trim().toLowerCase() === 'mermaid'

const key = new PluginKey<DecorationSet>('mermaid')
const drawn = new Map<string, Promise<string>>() // diagram text → SVG or an error's text, in the theme drawn now
const boxes = new Map<HTMLElement, string>() // the diagrams on the page → their text
let next = 0

type MermaidApi = typeof import('mermaid').default
let loading: Promise<MermaidApi> | undefined

function load(): Promise<MermaidApi> {
  return (loading ??= import('mermaid').then((m) => {
    m.default.initialize(config())
    return m.default
  }))
}

function config(): Parameters<MermaidApi['initialize']>[0] {
  const base = { startOnLoad: false, securityLevel: 'strict' } as const
  const look = paintedLook()
  if (!look || look.id === 'light' || look.id === 'dark') {
    const dark = look ? look.id === 'dark' : window.matchMedia?.('(prefers-color-scheme: dark)').matches
    return { ...base, theme: dark ? 'dark' : 'default' }
  }
  const t = complete(look.tokens)
  return {
    ...base,
    theme: 'base',
    themeVariables: {
      darkMode: t.mode === 'dark', background: t.surface, fontFamily: fontFamily(t.bodyFont), textColor: t.text, lineColor: t.quiet,
      primaryColor: mix(t.surface, t.accent, 0.18), primaryTextColor: t.text, primaryBorderColor: t.accent,
      secondaryColor: t.bar, tertiaryColor: t.background, noteBkgColor: t.bar, noteTextColor: t.text, noteBorderColor: t.line,
    },
  }
}

// Another theme: every diagram on the page is drawn again in it
onPainted(() => {
  drawn.clear()
  if (!loading) return
  void loading.then((m) => {
    m.initialize(config())
    for (const [box, text] of boxes) {
      if (box.isConnected) fill(box, text)
      else boxes.delete(box)
    }
  })
})

function fill(box: HTMLElement, text: string) {
  const p = draw(text)
  void p.then((svg) => {
    if (drawn.get(text) === p) box.innerHTML = svg
  })
}

function draw(text: string): Promise<string> {
  let p = drawn.get(text)
  if (!p) {
    p = load()
      .then((m) => m.render(`mermaid-${++next}`, text))
      .then((r) => r.svg)
      .catch((e: unknown) => `<pre class="mermaid-error">${String((e as Error)?.message ?? e).replace(/[<>&]/g, (c) => ({ '<': '&lt;', '>': '&gt;', '&': '&amp;' })[c]!)}</pre>`)
    drawn.set(text, p)
    if (drawn.size > 100) drawn.delete(drawn.keys().next().value!)
  }
  return p
}

function decorations(doc: PmNode): DecorationSet {
  const decos: Decoration[] = []
  doc.descendants((node, pos) => {
    if (node.type.name === 'codeBlock' && isMermaid(node.attrs.language) && node.textContent.trim()) {
      const text = node.textContent
      decos.push(Decoration.widget(pos + node.nodeSize, () => {
        const box = document.createElement('div')
        box.className = 'mermaid-diagram'
        box.contentEditable = 'false'
        box.style.cssText = 'display:flex;justify-content:center;padding:8px 0;overflow-x:auto'
        boxes.set(box, text)
        fill(box, text)
        return box
      }, { destroy: (box) => boxes.delete(box as HTMLElement), side: 1, key: `mermaid:${text}`, ignoreSelection: true }))
      return false
    }
    return true
  })
  return DecorationSet.create(doc, decos)
}

export const Mermaid = Extension.create({
  name: 'mermaid',
  addProseMirrorPlugins() {
    return [new Plugin<DecorationSet>({
      key,
      state: {
        init: (_, state) => decorations(state.doc),
        apply: (tr, set) => (tr.docChanged ? decorations(tr.doc) : set),
      },
      props: { decorations: (state) => key.getState(state) },
    })]
  },
})
