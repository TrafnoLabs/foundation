// A document's picture (forge 81d-2): TipTap's image with a caption and a
// place, drawn as it stands in a book, and taken from a file that is
// pasted or dropped, whose bytes it holds.

import Image from '@tiptap/extension-image'
import type { Editor } from '@tiptap/core'
import { Plugin } from '@tiptap/pm/state'
import type { EditorView } from '@tiptap/pm/view'
import { fitted, held, MOST, MOST_IN_ALL, placeOf, tries } from './pictures.ts'

// Raised on the editor's element to open the dialog for the picture
// selected, or to say what went wrong with one ({problem})
export const PICTURE_EVENT = 'rt-picture'

export interface PictureAttrs {
  src: string
  alt?: string | null
  caption?: string | null
  place?: string | null
}

// read draws a file again, small enough for a document and without the
// camera's hidden details, and gives its data URL
export async function read(file: File): Promise<string> {
  const bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' }).catch(() => {
    throw new Error(`${file.name || 'This file'} is no picture this browser can read.`)
  })
  try {
    let blob: Blob | null = null
    for (const t of tries(file.type)) {
      const { width, height } = fitted(bitmap.width, bitmap.height, t.longest)
      const canvas = document.createElement('canvas')
      canvas.width = width
      canvas.height = height
      const g = canvas.getContext('2d')!
      if (t.type === 'image/jpeg') { // which has nothing clear in it
        g.fillStyle = 'white' // paper, whatever the theme
        g.fillRect(0, 0, width, height)
      }
      g.drawImage(bitmap, 0, 0, width, height)
      blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, t.type, t.quality))
      if (blob && blob.size <= MOST) break
    }
    if (!blob) throw new Error('This picture could not be read.')
    return await new Promise<string>((done, failed) => {
      const r = new FileReader()
      r.onload = () => done(String(r.result))
      r.onerror = () => failed(new Error('This picture could not be read.'))
      r.readAsDataURL(blob)
    })
  } finally {
    bitmap.close()
  }
}

// roomFor tells whether a document has room for one more, in place of was
export function roomFor(doc: EditorView['state']['doc'], src: string, was = ''): string {
  return held(doc) - was.length + src.length > MOST_IN_ALL ? 'This page holds as many pictures as it can. Put this one on the next page.' : ''
}

const say = (view: EditorView, detail?: { problem: string }) => view.dom.dispatchEvent(new CustomEvent(PICTURE_EVENT, { bubbles: true, detail }))

// put adds a picture at a place, or between paragraphs where the cursor is:
// a paragraph is never cut in two by it
export function put(view: EditorView, attrs: PictureAttrs, at?: number) {
  const { state } = view
  const node = state.schema.nodes.image.create(attrs)
  const { $from } = state.selection
  if (at !== undefined || !$from.parent.isTextblock) {
    view.dispatch(at === undefined ? state.tr.replaceSelectionWith(node) : state.tr.insert(Math.min(at, state.doc.content.size), node))
    return
  }
  const first = $from.parentOffset === 0 && $from.parent.content.size > 0
  view.dispatch(state.tr.insert(first ? $from.before() : $from.after(), node).scrollIntoView())
}

// add puts files in as pictures, at a place or where the cursor is
async function add(view: EditorView, files: File[], at?: number) {
  for (const file of files) {
    try {
      const src = await read(file)
      const problem = roomFor(view.state.doc, src)
      if (problem) return void say(view, { problem })
      put(view, { src }, at)
    } catch (err) {
      say(view, { problem: (err as Error).message })
    }
  }
}

const pictures = (d: DataTransfer | null) => Array.from(d?.files ?? []).filter((f) => f.type.startsWith('image/'))

const kept = (name: string) => ({
  default: null,
  parseHTML: (el: HTMLElement) => el.getAttribute(`data-${name}`),
  renderHTML: (attrs: Record<string, unknown>) => (attrs[name] ? { [`data-${name}`]: String(attrs[name]) } : {}),
})

export const Picture = Image.extend({
  addAttributes() {
    return { ...this.parent?.(), caption: kept('caption'), place: kept('place') }
  },
  addNodeView() {
    return ({ node, editor }) => {
      const dom = document.createElement('figure')
      dom.className = 'rt-picture'
      const img = dom.appendChild(document.createElement('img'))
      const caption = dom.appendChild(document.createElement('figcaption'))
      const draw = (attrs: Record<string, unknown>) => {
        const src = String(attrs.src ?? '')
        if (img.getAttribute('src') !== src) img.src = src
        img.alt = String(attrs.alt ?? '')
        img.title = img.alt
        caption.textContent = String(attrs.caption ?? '')
        caption.hidden = !attrs.caption
        dom.dataset.place = placeOf(attrs.place)
      }
      draw(node.attrs)
      img.draggable = false // the figure is what is dragged
      dom.addEventListener('dblclick', () => { if (editor.isEditable) say(editor.view) })
      return {
        dom,
        update: (next) => {
          if (next.type !== node.type) return false
          draw(next.attrs)
          return true
        },
      }
    }
  },
  addProseMirrorPlugins() {
    return [...(this.parent?.() ?? []), new Plugin({
      props: {
        handlePaste: (view, e) => {
          const files = pictures(e.clipboardData)
          // a spreadsheet's or a word processor's cells come with a picture of them
          if (!view.editable || files.length === 0 || e.clipboardData?.types.includes('text/html')) return false
          void add(view, files)
          return true
        },
        handleDrop: (view, e) => {
          const files = pictures(e.dataTransfer)
          if (!view.editable || files.length === 0) return false
          e.preventDefault()
          void add(view, files, view.posAtCoords({ left: e.clientX, top: e.clientY })?.pos)
          return true
        },
      },
    })]
  },
})

// picked is the picture selected, when one is
export function picked(editor: Editor): PictureAttrs | undefined {
  return editor.isActive('image') ? (editor.getAttributes('image') as PictureAttrs) : undefined
}
