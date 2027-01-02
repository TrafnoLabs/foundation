import { useEffect, useRef } from 'react'
import { Box } from '@mui/material'
import { EditorContent, useEditor } from '@tiptap/react'
import type { EditorView } from '@tiptap/pm/view'
import { contentSx } from '../../../editors/richtext/contentSx.ts'
import { baseExtensions } from '../../../editors/richtext/extensions.ts'
import { enteredLink, pressedLink } from '../../../editors/richtext/linkPress.ts'
import { followLink } from '../../../editors/richtext/followLink.ts'
import { defaultStyles } from '../../../editors/richtext/styles.ts'

// A document shown read-only, such as a committed version
export function StaticRichText({ value, minHeight, maxHeight, onLink }: { value: Record<string, unknown>; minHeight?: number; maxHeight?: number; onLink?(href: string): boolean | Promise<boolean> }) {
  const follow = useRef(onLink)
  follow.current = onLink
  const press = (view: EditorView, href: string | undefined): boolean => {
    if (!href) return false
    void followLink(view, href, '', { onLink: follow.current })
    return true
  }
  const editor = useEditor({
    extensions: baseExtensions(), editable: false, content: value,
    editorProps: {
      // A link opens what it names: through onLink, else an outside page in a new tab
      handleClick: (view, _pos, event) => press(view, pressedLink(event.target)),
      handleDOMEvents: { click: (view, event) => press(view, enteredLink(event)) && (event.preventDefault(), true) },
    },
  }, [])
  const key = JSON.stringify(value)
  useEffect(() => {
    if (editor && !editor.isDestroyed) editor.commands.setContent(JSON.parse(key) as Record<string, unknown>, false)
  }, [editor, key])
  return (
    <Box sx={(theme) => {
      const content = contentSx(theme, defaultStyles)
      return { minHeight, maxHeight, overflow: 'auto', ...content, '& .ProseMirror a': { ...content['& .ProseMirror a'], cursor: 'pointer' } }
    }} data-doc-richtext-static>
      <EditorContent editor={editor} />
    </Box>
  )
}
