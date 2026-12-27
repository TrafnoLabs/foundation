// The formatting editor of a message box (forge 68z-1): the message as its
// readers will see it, with a toolbar, over the same Markdown. Enter is a
// new paragraph and Ctrl+Enter sends. Loaded only when it is opened.

import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Box, Button, Divider, IconButton, MenuItem, Paper, Popover, Popper, Select, Stack, TextField, Tooltip, Typography } from '@mui/material'
import CloseFullscreenIcon from '@mui/icons-material/CloseFullscreen'
import CodeIcon from '@mui/icons-material/Code'
import DataObjectIcon from '@mui/icons-material/DataObject'
import FormatBoldIcon from '@mui/icons-material/FormatBold'
import FormatItalicIcon from '@mui/icons-material/FormatItalic'
import FormatListBulletedIcon from '@mui/icons-material/FormatListBulleted'
import FormatListNumberedIcon from '@mui/icons-material/FormatListNumbered'
import FormatQuoteIcon from '@mui/icons-material/FormatQuote'
import InsertLinkIcon from '@mui/icons-material/InsertLink'
import StrikethroughSIcon from '@mui/icons-material/StrikethroughS'
import type { Level } from '@tiptap/extension-heading'
import { useEditor, useEditorState, type Editor } from '@tiptap/react'
import { Node as PMNode, Slice, type Schema } from '@tiptap/pm/model'
import { EmojiButton } from '../../emoji/EmojiPicker.tsx'
import { EmojiTyping } from '../../editors/richtext/emojiTyping.tsx'
import { StableEditorContent } from '../../editors/richtext/StableEditorContent.tsx'
import { suggestMentions, tokenAt, type Mentionable } from '../../ui/renderers/doc/composerText.ts'
import { safeHref } from '../markdown/links.ts'
import { docOf, markdownOf, type DocNode } from '../markdown/messageDoc.ts'
import { messageTextSx } from '../markdown/MessageText.tsx'
import type { MessageBoxProps } from './MessageBox.tsx'
import { MentionMenu } from './MentionMenu.tsx'
import { pastedMarkdown } from './pasted.ts'
import { messageExtensions } from './richMessage.ts'

const mac = /Mac|iPhone|iPad/.test(navigator.platform)
const ctrl = (key: string) => (mac ? '⌘' + key : 'Ctrl+' + key)

function sliceOf(schema: Schema, markdown: string): Slice {
  const doc = PMNode.fromJSON(schema, docOf(markdown))
  return new Slice(doc.content, doc.firstChild?.isTextblock ? 1 : 0, doc.lastChild?.isTextblock ? 1 : 0)
}

export default function RichMessageBox({ value, onChange, onSubmit, onBlur, people = [], label, showLabel, placeholder, rows, disabled, compact, focus, onCollapse }: MessageBoxProps & { focus: boolean; onCollapse: () => void }) {
  const written = useRef(value) // the Markdown the document stands for
  const live = useRef({ onChange, onSubmit, onBlur })
  useLayoutEffect(() => {
    live.current = { onChange, onSubmit, onBlur }
  })
  const [linking, setLinking] = useState<{ href: string; text: string }>()
  const openLink = useRef<() => void>(() => {})
  const editor = useEditor({
    extensions: messageExtensions(),
    content: docOf(value),
    editable: !disabled,
    autofocus: focus ? 'end' : false,
    editorProps: {
      attributes: { role: 'textbox', 'aria-multiline': 'true', 'aria-label': label },
      handleKeyDown: (_view, e) => {
        const modified = e.ctrlKey || e.metaKey
        if (modified && e.key === 'Enter' && live.current.onSubmit) {
          live.current.onSubmit()
          return true
        }
        if (modified && !e.shiftKey && e.key.toLowerCase() === 'k') {
          openLink.current()
          return true
        }
        return false
      },
      // Pasted Markdown is formatted, as it will be for readers
      clipboardTextParser: (text, _context, _plain, view) => sliceOf(view.state.schema, text),
      // and so is what was copied from a page, read as the plain box reads
      // it (forge 099-083); what this editor copied it takes as it is
      handlePaste: (view, e) => {
        const data = e.clipboardData
        const html = data?.getData('text/html') ?? ''
        if (!data || !html || html.includes('data-pm-slice') || view.state.selection.$from.parent.type.spec.code) return false
        const markdown = pastedMarkdown(data)
        if (markdown) {
          view.dispatch(view.state.tr.replaceSelection(sliceOf(view.state.schema, markdown)).scrollIntoView().setMeta('paste', true).setMeta('uiEvent', 'paste'))
          return true
        }
        const text = data.getData('text/plain')
        return data.files.length === 0 && text !== '' && view.pasteText(text)
      },
    },
    onUpdate: ({ editor: e }) => {
      written.current = markdownOf(e.getJSON() as DocNode)
      live.current.onChange(written.current)
    },
    onBlur: () => live.current.onBlur?.(),
  })
  useEffect(() => {
    if (!editor || value === written.current) return
    written.current = value // sent and emptied, or filled from elsewhere
    editor.commands.setContent(docOf(value), false)
  }, [editor, value])
  useEffect(() => {
    editor?.setEditable(!disabled, false)
  }, [editor, disabled])
  useEffect(() => {
    openLink.current = () => {
      if (!editor) return
      editor.commands.extendMarkRange('link')
      const { from, to } = editor.state.selection
      setLinking({ href: String(editor.getAttributes('link').href ?? ''), text: editor.state.doc.textBetween(from, to, ' ') })
    }
  }, [editor])

  if (!editor) return null
  return (
    <Paper variant="outlined" sx={{ flex: 1, minWidth: 0, bgcolor: 'transparent', '&:focus-within': { borderColor: 'primary.main' } }} data-message-editor>
      {showLabel && <Typography variant="caption" color="text.secondary" component="div" sx={{ px: 1.5, pt: 0.75 }}>{label}</Typography>}
      <Toolbar editor={editor} disabled={disabled} compact={compact} long={!!rows} onLink={() => openLink.current()} onCollapse={onCollapse} />
      <Divider />
      <Box
        sx={(theme) => ({
          position: 'relative', px: 1.5, py: 1, maxHeight: rows ? '60vh' : '45vh', overflowY: 'auto',
          '& .ProseMirror': { ...messageTextSx(theme), outline: 'none', minHeight: `${Math.max(3, rows ?? 0) * 1.6}em` },
          '& .ProseMirror li > p': { display: 'block' },
          '& [data-kept]': { opacity: 0.8 },
        })}>
        {editor.isEmpty && placeholder && (
          <Typography color="text.disabled" sx={{ position: 'absolute', pointerEvents: 'none' }}>{placeholder}</Typography>
        )}
        <MentionTyping editor={editor} people={people}>
          <EmojiTyping editor={editor} disabled={disabled}>
            <StableEditorContent editor={editor} />
          </EmojiTyping>
        </MentionTyping>
      </Box>
      {linking && <LinkForm editor={editor} start={linking} onClose={() => setLinking(undefined)} />}
    </Paper>
  )
}

function Toolbar({ editor, disabled, compact, long, onLink, onCollapse }: { editor: Editor; disabled?: boolean; compact?: boolean; long?: boolean; onLink: () => void; onCollapse: () => void }) {
  const on = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      bold: e.isActive('bold'), italic: e.isActive('italic'), strike: e.isActive('strike'), code: e.isActive('code'), codeBlock: e.isActive('codeBlock'),
      bullet: e.isActive('bulletList'), ordered: e.isActive('orderedList'), quote: e.isActive('blockquote'), link: e.isActive('link'),
      heading: e.isActive('heading') ? Number(e.getAttributes('heading').level) : 0,
    }),
  })
  const button = (title: string, icon: ReactNode, run: () => void, pressed?: boolean, hint?: string) => (
    <Tooltip title={hint ? `${title} (${hint})` : title}>
      <span>
        {/* The text keeps its selection */}
        <IconButton size="small" aria-label={title} aria-pressed={pressed} color={pressed ? 'primary' : 'default'} disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={run} sx={compact ? { width: 44, height: 44 } : undefined}>
          {icon}
        </IconButton>
      </span>
    </Tooltip>
  )
  const run = () => editor.chain().focus()
  return (
    <Stack direction="row" role="toolbar" aria-label="Formatting" sx={{ px: 0.5, py: 0.25, alignItems: 'center' }}>
      {/* On a phone the buttons scroll, and the way back stays in reach */}
      <Stack direction="row" sx={{ flex: 1, minWidth: 0, overflowX: 'auto', alignItems: 'center' }}>
        {long && (
          <Select variant="standard" disableUnderline value={on.heading} disabled={disabled} inputProps={{ 'aria-label': 'Text style' }}
            onChange={(e) => {
              const level = Number(e.target.value)
              if (level) run().setHeading({ level: level as Level }).run()
              else run().setParagraph().run()
            }}
            // The text is written in again, not the menu
            MenuProps={{ disableRestoreFocus: true }}
            sx={{ mx: 1, minWidth: 92, flexShrink: 0, typography: 'body2', ...(compact ? { height: 44 } : {}) }}>
            <MenuItem value={0}>Text</MenuItem>
            {(on.heading > 3 ? [1, 2, 3, on.heading] : [1, 2, 3]).map((l) => <MenuItem key={l} value={l}>Heading {l}</MenuItem>)}
          </Select>
        )}
        {button('Bold', <FormatBoldIcon fontSize="small" />, () => run().toggleBold().run(), on.bold, ctrl('B'))}
        {button('Italic', <FormatItalicIcon fontSize="small" />, () => run().toggleItalic().run(), on.italic, ctrl('I'))}
        {button('Strikethrough', <StrikethroughSIcon fontSize="small" />, () => run().toggleStrike().run(), on.strike)}
        {button('Link', <InsertLinkIcon fontSize="small" />, onLink, on.link, ctrl('K'))}
        {button('Code', <CodeIcon fontSize="small" />, () => run().toggleMark('code').run(), on.code, ctrl('E'))}
        {button('Code block', <DataObjectIcon fontSize="small" />, () => run().toggleCodeBlock().run(), on.codeBlock)}
        {button('Bulleted list', <FormatListBulletedIcon fontSize="small" />, () => run().toggleBulletList().run(), on.bullet)}
        {button('Numbered list', <FormatListNumberedIcon fontSize="small" />, () => run().toggleOrderedList().run(), on.ordered)}
        {button('Quote', <FormatQuoteIcon fontSize="small" />, () => run().toggleBlockquote().run(), on.quote)}
      </Stack>
      {!compact && <EmojiButton disabled={disabled} onPick={(char) => run().insertContent({ type: 'text', text: char }).run()} />}
      {button('Close the formatting editor', <CloseFullscreenIcon fontSize="small" />, onCollapse)}
    </Stack>
  )
}

function LinkForm({ editor, start, onClose }: { editor: Editor; start: { href: string; text: string }; onClose: () => void }) {
  const [href, setHref] = useState(start.href)
  const [text, setText] = useState(start.text)
  // example.com is a web page, ana@example.com a mail address
  const typed = href.trim()
  const url = !typed ? undefined : safeHref(typed) ?? (/^[\w+-]+:/.test(typed) ? undefined : safeHref((/^[^\s/@]+@[^\s/@]+$/.test(typed) ? 'mailto:' : 'https://') + typed))
  const at = editor.view.coordsAtPos(editor.state.selection.from)
  const save = () => {
    if (!url) return
    const same = text === start.text && start.text !== ''
    if (same) editor.chain().focus().setLink({ href: url }).run()
    else editor.chain().focus().insertContent({ type: 'text', text: text.trim() || typed, marks: [{ type: 'link', attrs: { href: url } }] }).unsetMark('link').run()
    onClose()
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key !== 'Enter') return
    e.preventDefault()
    save()
  }
  return (
    <Popover open onClose={onClose} anchorReference="anchorPosition" anchorPosition={{ left: at.left, top: at.bottom + 4 }}>
      <Stack spacing={1.5} sx={{ p: 2, width: 320 }} onKeyDown={onKeyDown}>
        <TextField size="small" label="Address" autoFocus value={href} onChange={(e) => setHref(e.target.value)} placeholder="https://" error={typed !== '' && !url} helperText={typed !== '' && !url ? 'Links go to a web page, an email address or a phone number.' : undefined} />
        <TextField size="small" label="Text" value={text} onChange={(e) => setText(e.target.value)} />
        <Stack direction="row" spacing={1} sx={{ justifyContent: 'flex-end' }}>
          {start.href && <Button color="inherit" onClick={() => { editor.chain().focus().unsetLink().run(); onClose() }}>Remove link</Button>}
          <Button color="inherit" onClick={onClose}>Cancel</Button>
          <Button variant="contained" disabled={!url} onClick={save}>Save</Button>
        </Stack>
      </Stack>
    </Popover>
  )
}

// @ offers people as in the plain box. It wraps the editor's content,
// always in the same place in the tree (as EmojiTyping does).
function MentionTyping({ editor, people, children }: { editor: Editor; people: readonly Mentionable[]; children: ReactNode }) {
  const [active, setActive] = useState(0)
  const [dismissed, setDismissed] = useState<number>()
  const token = useEditorState({
    editor,
    selector: ({ editor: e }) => {
      const { empty, $from } = e.state.selection
      if (!empty || !e.isFocused || !$from.parent.isTextblock || $from.parent.type.spec.code || e.isActive('code')) return null
      const before = $from.parent.textBetween(0, $from.parentOffset, undefined, '\n')
      const t = tokenAt(before, before.length)
      return t ? { query: t.query, from: $from.pos - (t.end - t.start), to: $from.pos } : null
    },
  })
  const choices = token && token.from !== dismissed ? suggestMentions(people, token.query) : []
  const at = Math.min(active, Math.max(0, choices.length - 1))
  const choose = (i: number) => {
    if (!token || !choices[i]) return
    editor.chain().focus().insertContentAt({ from: token.from, to: token.to }, { type: 'text', text: `@${choices[i].name} ` }).run()
    setActive(0)
  }
  const onKeyDownCapture = (e: KeyboardEvent) => {
    if (choices.length === 0 || !token) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') setActive((at + (e.key === 'ArrowDown' ? 1 : choices.length - 1)) % choices.length)
    else if ((e.key === 'Enter' && !e.ctrlKey && !e.metaKey) || e.key === 'Tab') choose(at)
    else if (e.key === 'Escape') setDismissed(token.from)
    else {
      setActive(0)
      return
    }
    e.preventDefault()
    e.stopPropagation()
  }
  const anchor = () => {
    const c = editor.view.coordsAtPos(Math.min(token!.from, editor.state.doc.content.size))
    return new DOMRect(c.left, c.top, 0, c.bottom - c.top)
  }
  return (
    <span onKeyDownCapture={onKeyDownCapture} style={{ display: 'contents' }}>
      {children}
      {choices.length > 0 && token && (
        <Popper open anchorEl={{ getBoundingClientRect: anchor }} placement="top-start" sx={{ zIndex: 'tooltip' }}>
          <Paper elevation={6} sx={{ my: 0.5, minWidth: 260, maxHeight: 280, overflow: 'auto' }}>
            <MentionMenu people={choices} active={at} onChoose={choose} />
          </Paper>
        </Popper>
      )}
    </span>
  )
}
