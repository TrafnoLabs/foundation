import { Extension } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import type { Range } from '../richtext/find.ts'

// What a citation marks in a Word file that is shown (forge 84c-3): the
// top-level blocks its passage is in, and in them the sentence that says
// what was claimed
export interface Marked {
  blocks: readonly number[]
  sentence?: Range
}

export const markedKey = new PluginKey<DecorationSet>('filePassage')

export const PassageMarks = Extension.create({
  name: 'filePassage',
  addProseMirrorPlugins() {
    return [
      new Plugin<DecorationSet>({
        key: markedKey,
        state: {
          init: () => DecorationSet.empty,
          apply(tr, value) {
            const marked = tr.getMeta(markedKey) as Marked | undefined
            if (!marked) return tr.docChanged ? DecorationSet.empty : value
            const all: Decoration[] = []
            tr.doc.forEach((node, offset, index) => {
              if (marked.blocks.includes(index)) all.push(Decoration.node(offset, offset + node.nodeSize, { class: 'file-passage' }))
            })
            if (marked.sentence) all.push(Decoration.inline(marked.sentence.from, marked.sentence.to, { class: 'file-sentence' }))
            return DecorationSet.create(tr.doc, all)
          },
        },
        props: { decorations: (state) => markedKey.getState(state) },
      }),
    ]
  },
})
