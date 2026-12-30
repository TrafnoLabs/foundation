// A document's headings typed all in capitals, drawn in mixed case (forge
// 099-141). A decoration: the document, what is copied out as a file and what
// is searched keep what was typed, which shows while the heading is edited.

import { Extension } from '@tiptap/core'
import type { Node } from '@tiptap/pm/model'
import { Plugin, PluginKey, type EditorState } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { loweredRanges } from '../../components/markdown/headingCase.ts'

interface CaseState {
  focused: boolean
  set: DecorationSet
}

const key = new PluginKey<CaseState>('headingCase')

// A heading, or the title of a toggle drawn as one
const isHeading = (node: Node, parent: Node | null) => node.type.name === 'heading' || (node.type.name === 'toggleTitle' && Number(parent?.attrs.level ?? 0) > 0)

function decorate(state: EditorState, focused: boolean): DecorationSet {
  const { from, to } = state.selection
  const decos: Decoration[] = []
  state.doc.descendants((node, pos, parent) => {
    if (!isHeading(node, parent)) return !node.isTextblock
    if (focused && from <= pos + node.nodeSize && to >= pos) return false
    // One character for each place in the document, so an offset is a place
    let text = ''
    node.forEach((child) => {
      text += child.isText && !child.marks.some((m) => m.type.name === 'code') ? child.text : ' '.repeat(child.nodeSize)
    })
    for (const r of loweredRanges(text)) decos.push(Decoration.inline(pos + 1 + r.from, pos + 1 + r.to, { style: 'text-transform: lowercase' }))
    return false
  })
  return DecorationSet.create(state.doc, decos)
}

export const HeadingCase = Extension.create({
  name: 'headingCase',
  addProseMirrorPlugins() {
    return [
      new Plugin<CaseState>({
        key,
        state: {
          init: (_c, state) => ({ focused: false, set: decorate(state, false) }),
          apply(tr, prev, _old, state) {
            // TipTap tells its transactions when the editor is entered and left
            const focused = tr.getMeta('focus') ? true : tr.getMeta('blur') ? false : prev.focused
            if (!tr.docChanged && focused === prev.focused && !(focused && tr.selectionSet)) return prev
            return { focused, set: decorate(state, focused) }
          },
        },
        props: { decorations: (state) => key.getState(state)?.set },
      }),
    ]
  },
})
