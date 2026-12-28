// doc.file (forge 84c-3): a PDF or Word file of a space's library, in the
// views the workbench's tab has, through the library's own addresses.

import { lazy, Suspense, useCallback, useEffect, useMemo, useRef } from 'react'
import { Box } from '@mui/material'
import { goTo } from '../../../editors/file/places.ts'
import { useLiveTenant } from '../../../live/index.ts'
import { MessageFiles } from '../../../services/MessageFiles.ts'
import type { RendererProps } from '../../points.ts'

const PdfView = lazy(() => import('../../../editors/file/PdfView.tsx'))
const WordView = lazy(() => import('../../../editors/file/WordView.tsx'))

const str = (v: unknown) => (typeof v === 'string' ? v : '')

export default function DocFile(p: RendererProps) {
  const tenant = useLiveTenant()
  const file = (p.props.file ?? {}) as Record<string, unknown>
  const [space, volume, path] = [str(file.space), str(file.volume), str(file.path)]
  const source = useMemo(() => MessageFiles.libraryFile(tenant, { space, volume, path }), [tenant, space, volume, path])
  const place = `library:${space}/${volume}/${path}`

  // The passage asked for; one taken away is unmarked
  const highlight = (p.props.highlight ?? {}) as Record<string, unknown>
  const passage = str(highlight.text)
  const line = Number(highlight.line) || 0
  const shown = useRef(false)
  useEffect(() => {
    if (passage && line) goTo(place, { passage: { lines: [line, line + passage.trimEnd().split('\n').length - 1], claim: passage } })
    else if (shown.current) goTo(place, {})
    shown.current = !!passage
  }, [place, passage, line])

  const latest = useRef(p)
  useEffect(() => {
    latest.current = p
  })
  const last = useRef('')
  const onSelect = useCallback((picked: { text: string; context: string }) => {
    if (picked.text === last.current || !latest.current.handles('select')) return
    last.current = picked.text
    latest.current.emit('select', picked)
  }, [])

  const View = /\.docx$/i.test(path) ? WordView : PdfView
  const height = typeof p.props.height === 'number' ? p.props.height : undefined
  return (
    <Box sx={{ height: height ?? '75vh', minHeight: 320, border: 1, borderColor: 'divider', borderRadius: 1, overflow: 'hidden' }}>
      <Suspense>
        <View key={place} source={source} name={path.split('/').at(-1) ?? ''} place={place} onSelect={onSelect} />
      </Suspense>
    </Box>
  )
}
