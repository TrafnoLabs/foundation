// What a link in a document somebody types in does (forge 099-174): a click
// puts the cursor in it, so a pointer resting on one says how to follow it.

import { useEffect, useState } from 'react'
import type { Editor } from '@tiptap/react'
import { Paper, Popper, Typography } from '@mui/material'
import { modifierKey } from '../../components/keys.ts'
import { linkedHeading } from './followLink.ts'
import { pressedLink } from './linkPress.ts'

// What following it does
function leads(editor: Editor, href: string): string {
  if (href.startsWith('#')) {
    const heading = linkedHeading(editor.state.doc, href)
    return heading ? `to go to “${heading.text}”` : ''
  }
  return /^workbench:/i.test(href) ? 'to open it in Axiom' : `to open ${href.replace(/^(https?:\/\/|mailto:)/i, '')}`
}

export function LinkHint({ editor }: { editor: Editor }) {
  const [over, setOver] = useState<{ link: Element; href: string }>()
  useEffect(() => {
    const dom = editor.view.dom
    let timer: ReturnType<typeof setTimeout> | undefined
    const hide = () => {
      clearTimeout(timer)
      setOver(undefined)
    }
    const enter = (e: PointerEvent) => {
      hide()
      const href = pressedLink(e.target)
      const link = (e.target as Element).closest('a[href]')
      if (e.pointerType !== 'mouse' || !editor.isEditable || !href || !link || link.closest('.rt-toc')) return
      timer = setTimeout(() => link.isConnected && setOver({ link, href }), 400)
    }
    dom.addEventListener('pointerover', enter)
    dom.addEventListener('pointerleave', hide)
    dom.addEventListener('pointerdown', hide)
    editor.on('update', hide)
    window.addEventListener('scroll', hide, true)
    return () => {
      hide()
      dom.removeEventListener('pointerover', enter)
      dom.removeEventListener('pointerleave', hide)
      dom.removeEventListener('pointerdown', hide)
      editor.off('update', hide)
      window.removeEventListener('scroll', hide, true)
    }
  }, [editor])
  const what = over && leads(editor, over.href)
  if (!over) return null
  return (
    <Popper open anchorEl={over.link} placement="bottom-start" sx={{ zIndex: 'tooltip', pointerEvents: 'none' }}>
      <Paper elevation={4} sx={{ px: 1, py: 0.5, mt: 0.5, maxWidth: 360 }}>
        <Typography variant="caption" noWrap component="div">{what ? `${modifierKey}-click ${what}` : 'The heading this link names is no longer here'}</Typography>
      </Paper>
    </Popper>
  )
}
