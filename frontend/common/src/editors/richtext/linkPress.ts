// A link pressed in a document (forge 099-151). The views open it themselves,
// in a tab of its own or in Axiom, so the browser must not follow it as well:
// in a document nobody may type in, a link is an ordinary one to the browser,
// which would go there in place of Axiom.

import { Extension } from '@tiptap/core'
import { Plugin } from '@tiptap/pm/state'

// The address of the link an event landed on
export function pressedLink(target: EventTarget | null): string | undefined {
  const at = target as { closest?(selector: string): { getAttribute(name: string): string | null } | null } | null
  return at?.closest?.('a[href]')?.getAttribute('href') || undefined
}

// The same for Enter on a link a reader reached with Tab: a click no pointer
// made, which ProseMirror's handleClick never hears of
export function enteredLink(event: { detail: number; target: EventTarget | null }): string | undefined {
  return event.detail === 0 ? pressedLink(event.target) : undefined
}

export const linkPressPlugin = () => new Plugin({
  props: {
    handleDOMEvents: {
      click(_view, event) {
        if (pressedLink(event.target)) event.preventDefault()
        return false
      },
    },
  },
})

export const LinkPress = Extension.create({
  name: 'linkPress',
  addProseMirrorPlugins: () => [linkPressPlugin()],
})
