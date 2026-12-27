// Pictures in rendered Markdown (forge 170j-11): shown with their title as a
// caption, and opened at full size by a click where nothing is edited.

import { StateEffect } from '@codemirror/state'
import { type EditorView, WidgetType } from '@codemirror/view'

// Where a relative address in a text leads, such as a picture beside the
// file; undefined when it leads to no picture
export type PictureOf = (url: string) => string | undefined

// The pictures are looked for again, as the text's place has changed
export const refreshPictures = StateEffect.define<null>()

// What a picture is loaded from: an address as it is, a relative one where
// picture says. Undefined shows its description in its place.
export function pictureSource(url: string, picture?: PictureOf): string | undefined {
  return /^([a-z][a-z0-9+.-]*:|\/)/i.test(url) ? url : picture?.(url)
}

export interface Picture {
  src?: string
  alt: string
  title: string
  opens: boolean // a click opens it
}

export function pictureElement(view: EditorView, p: Picture): HTMLElement {
  if (!p.src) {
    const text = document.createElement('span')
    text.className = 'cm-lp-picture-text'
    text.textContent = p.alt || p.title
    return text
  }
  const { src } = p
  const img = document.createElement('img')
  img.className = 'cm-lp-image'
  img.alt = p.alt
  // Its height is known only now
  img.onload = img.onerror = () => view.requestMeasure()
  img.src = src
  if (p.opens) {
    img.classList.add('cm-lp-image-opens')
    img.title = 'Open full size'
    img.onclick = () => window.open(src, '_blank', 'noopener,noreferrer')
  }
  if (!p.title) return img
  const figure = document.createElement('span')
  figure.className = 'cm-lp-figure'
  const caption = document.createElement('span')
  caption.className = 'cm-lp-caption'
  caption.textContent = p.title
  figure.append(img, caption)
  return figure
}

export class PictureWidget extends WidgetType {
  readonly picture: Picture

  constructor(picture: Picture) {
    super()
    this.picture = picture
  }

  eq(other: PictureWidget) {
    const a = this.picture
    const b = other.picture
    return a.src === b.src && a.alt === b.alt && a.title === b.title && a.opens === b.opens
  }

  toDOM(view: EditorView) {
    return pictureElement(view, this.picture)
  }
}
