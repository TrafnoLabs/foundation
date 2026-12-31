// What acts by itself, not through a handler of the page it is on, takes no
// presses where a page only shows how its app will be (forge 97c-2): the
// server holds back what handlers send there, and cannot hold back these.

import { Box } from '@mui/material'
import type { ComponentType } from 'react'
import type { RendererContribution, RendererProps } from '../points.ts'

const ACTS = new Set(['app.menu', 'app.panels', 'app.preview', 'chat.attach', 'chat.book', 'chat.composer', 'connection.form', 'feedback.action', 'feedback.crm', 'feedback.status', 'feedback.ticket', 'feedback.triage', 'form.fill', 'guide.lesson', 'mail.caution', 'mail.devices', 'mail.moves', 'mui.fileDrop', 'people.card'])

const made = new Map<string, RendererContribution>()

export function still(c: RendererContribution): RendererContribution {
  if (!ACTS.has(c.id)) return c
  const had = made.get(c.id)
  if (had) return had
  const Acts = c.component as ComponentType<RendererProps>
  const out = {
    ...c,
    component: (p: RendererProps) => (
      <Box inert>
        <Acts {...p} />
      </Box>
    ),
  }
  made.set(c.id, out)
  return out
}
