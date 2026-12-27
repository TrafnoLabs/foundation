// Lines of a page a reader is not shown (the documentation's index leaves
// out guides of applications that are not installed, forge 170j-12). Only
// what is drawn changes: the text everyone shares keeps them.

import { type EditorState, type Extension, StateField } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView } from '@codemirror/view'

const gone = Decoration.replace({ block: true })

export function hiddenLines(find: (lines: Iterable<string>) => number[]): Extension {
  const draw = (state: EditorState): DecorationSet => {
    const ranges: { from: number; to: number; last: number }[] = []
    for (const n of find(state.doc.iterLines())) {
      const line = state.doc.line(n)
      const before = ranges.at(-1)
      if (before?.last === n - 1) Object.assign(before, { to: line.to, last: n })
      else ranges.push({ from: line.from, to: line.to, last: n })
    }
    return Decoration.set(ranges.map((r) => gone.range(r.from, r.to)))
  }
  return StateField.define<DecorationSet>({
    create: draw,
    update: (drawn, tr) => (tr.docChanged ? draw(tr.state) : drawn),
    provide: (field) => EditorView.decorations.from(field),
  })
}
