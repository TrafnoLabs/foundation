import type { Node } from '@tiptap/pm/model'
import type { Range } from '../richtext/find.ts'

// Where the words a server read in some top-level blocks of a document are in
// it: it reads each run of white space, and what lies between two blocks, as
// one space. undefined when they are not there.
export function whereSaid(doc: Node, blocks: readonly number[], words: string): Range | undefined {
  let text = ''
  const at: number[] = [] // each character's position
  const space = (pos: number) => {
    if (!text || text.endsWith(' ')) return
    text += ' '
    at.push(pos)
  }
  doc.forEach((block, offset, index) => {
    if (!blocks.includes(index)) return
    space(offset)
    const read = (node: Node, pos: number) => {
      if (node.isText) {
        for (let i = 0; i < (node.text ?? '').length; i++) {
          if (/\s/.test(node.text![i])) space(pos + i)
          else {
            text += node.text![i]
            at.push(pos + i)
          }
        }
      } else space(pos)
    }
    read(block, offset)
    block.descendants((node, pos) => read(node, offset + 1 + pos))
  })
  const wanted = words.replace(/\s+/g, ' ').trim()
  const i = wanted ? text.indexOf(wanted) : -1
  return i < 0 ? undefined : { from: at[i], to: at[i + wanted.length - 1] + 1 }
}
