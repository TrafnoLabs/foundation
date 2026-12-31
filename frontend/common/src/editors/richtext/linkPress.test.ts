import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { EditorView } from '@tiptap/pm/view'
import { enteredLink, linkPressPlugin, pressedLink } from './linkPress.ts'

// What a click lands on: a word in a link, or one beside it
const inLink = (href: string) => ({ closest: () => ({ getAttribute: () => href }) }) as unknown as EventTarget
const beside = { closest: () => null } as unknown as EventTarget

test('the browser does not follow a link the document opens itself', () => {
  const press = (target: EventTarget) => {
    let prevented = false
    const event = { target, detail: 1, preventDefault: () => (prevented = true) } as unknown as PointerEvent
    const plugin = linkPressPlugin()
    const handled = plugin.props.handleDOMEvents!.click!.call(plugin, {} as EditorView, event)
    return { prevented, handled }
  }
  // not said to be handled, so what is around the document still hears it
  assert.deepEqual(press(inLink('https://www.trafnoai.com/')), { prevented: true, handled: false })
  assert.deepEqual(press(beside), { prevented: false, handled: false })
})

test('the link pressed, by a pointer or by Enter', () => {
  assert.equal(pressedLink(inLink('workbench:doc/1')), 'workbench:doc/1')
  assert.equal(pressedLink(inLink('')), undefined)
  assert.equal(pressedLink(beside), undefined)
  assert.equal(pressedLink(null), undefined)
  assert.equal(enteredLink({ detail: 0, target: inLink('https://a.example/') }), 'https://a.example/')
  assert.equal(enteredLink({ detail: 1, target: inLink('https://a.example/') }), undefined)
})
