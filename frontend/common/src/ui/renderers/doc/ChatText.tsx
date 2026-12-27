// chat.text and chat.textField (forge 68z-1): a message's Markdown drawn for
// its readers, and a field a message or post is written in.

import { useEffect, useMemo, useRef, useState } from 'react'
import { Box } from '@mui/material'
import { markdownOf, postDoc, type DocNode } from '../../../components/markdown/messageDoc.ts'
import MessageText from '../../../components/markdown/MessageText.tsx'
import { MessageBox } from '../../../components/message/MessageBox.tsx'
import { log } from '../../../logging/index.ts'
import { openWorkbenchLink } from '../../../workbench/links.ts'
import type { RendererProps } from '../../points.ts'
import { useCompact } from '../../compact.ts'
import { useUiHost } from '../../UiHostContext.ts'
import { mentionables } from './composerText.ts'

const str = (v: unknown) => (typeof v === 'string' ? v : '')

export function ChatText(p: RendererProps) {
  const { registry } = useUiHost()
  const text = str(p.props.text)
  if (!text) return null
  const open = registry && ((href: string) => void openWorkbenchLink(registry, href).catch((err: unknown) => log.In('ui').fromError(err).warn('cannot open the link')))
  return <MessageText text={text} onLink={open} images={p.props.images === true} />
}

function startOf(from: string): string {
  const doc = JSON.parse(from) as DocNode | null
  return doc && typeof doc === 'object' && Array.isArray(doc.content) ? markdownOf(doc) : ''
}

export function ChatTextField(p: RendererProps) {
  const compact = useCompact()
  const bound = p.node.bind?.value !== undefined
  const server = str(p.props.value)
  const [text, setText] = useState(server)
  const [seen, setSeen] = useState(server)
  const [sent, setSent] = useState<string[]>([]) // told to the server and not yet heard back
  if (server !== seen) {
    setSeen(server)
    const at = sent.indexOf(server)
    if (at >= 0) setSent(sent.slice(at + 1)) // our own, and older than what is typed by now
    else {
      setSent([])
      setText(server)
    }
  }
  // A document to begin from, such as a published post's body, until
  // something else is typed (forge 099-083)
  const from = JSON.stringify(p.props.from ?? null)
  const start = useMemo(() => startOf(from), [from])
  const [begun, setBegun] = useState('')
  const [typed, setTyped] = useState(false)
  if (!typed && start !== begun && text === begun && (server === '' || server === begun)) {
    setBegun(start)
    setText(start)
  }
  // The same text as a document, where the page asks for one
  const setLocal = useRef(p.setLocal)
  useEffect(() => {
    setLocal.current = p.setLocal
  })
  const wantsDoc = p.node.bind?.doc !== undefined
  useEffect(() => {
    if (wantsDoc) setLocal.current('doc', postDoc(text) ?? null)
  }, [wantsDoc, text])
  useEffect(() => {
    if (begun) setLocal.current('value', begun)
  }, [begun])
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const waiting = useRef<string>(undefined)
  const tell = (value: string) => {
    clearTimeout(timer.current)
    waiting.current = undefined
    if (!p.handles('change')) return
    setSent((s) => [...s.slice(-50), value])
    p.emit('change', { value })
  }
  useEffect(() => () => clearTimeout(timer.current), [])
  const change = (value: string) => {
    setTyped(true) // clearing the field must not bring the document back
    setText(value)
    if (bound && p.setLocal('value', value)) {
      setSeen(value)
      p.emit('change', { value })
      return
    }
    const wait = Number(p.props.debounce ?? 0)
    clearTimeout(timer.current)
    if (wait <= 0) return tell(value)
    waiting.current = value
    timer.current = setTimeout(() => tell(value), wait)
  }
  const flush = () => {
    if (waiting.current !== undefined) tell(waiting.current)
  }
  const rows = typeof p.props.rows === 'number' ? p.props.rows : undefined
  return (
    <Box sx={{ display: 'flex', width: '100%' }}>
      <MessageBox value={text} onChange={change} rows={rows} showLabel={p.props.hideLabel !== true} label={str(p.props.label) || 'Text'} placeholder={str(p.props.placeholder) || undefined}
        people={mentionables(p.props.mentions)} disabled={p.props.disabled === true} compact={compact} startOpen={p.props.open === true}
        onSubmit={p.handles('submit') ? () => { flush(); p.emit('submit', { value: text }) } : undefined}
        onBlur={() => { flush(); if (p.handles('blur')) p.emit('blur', { value: text }) }} />
    </Box>
  )
}
