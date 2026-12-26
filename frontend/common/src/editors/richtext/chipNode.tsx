// The smart chip node (forge 35b-4, chips.ts): an inline atom a document
// file holds, drawn by ChipView. A record's chip shows its title and
// status live, through a records.get subscription of its own while it is
// in view; the label stored with it is what the derived Markdown and a
// reader without access see.

import { Node, mergeAttributes } from '@tiptap/core'
import { NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react'
import { Box } from '@mui/material'
import PersonIcon from '@mui/icons-material/PersonOutlined'
import EventIcon from '@mui/icons-material/EventOutlined'
import DescriptionIcon from '@mui/icons-material/DescriptionOutlined'
import LinkIcon from '@mui/icons-material/LinkOutlined'
import { useQuery } from '../../live/useQuery.ts'
import { chipText, type ChipAttrs } from './chips.ts'

type RecordData = Record<string, unknown> & { _title?: string }

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

function titleOf(r: RecordData | null | undefined): string {
  if (!r) return ''
  return str(r._title ?? r.title ?? r.name ?? r.subject)
}

function statusOf(r: RecordData | null | undefined): string {
  if (!r) return ''
  const s = r.status ?? r.stage ?? (r.trashedAt ? 'In the trash' : undefined)
  return typeof s === 'string' || typeof s === 'number' ? String(s) : ''
}

function LiveRecord({ attrs }: { attrs: ChipAttrs }) {
  const { data } = useQuery<RecordData | null>(attrs.entity && attrs.id ? 'records.get' : undefined, { entity: attrs.entity, id: attrs.id })
  const title = titleOf(data) || attrs.label || 'Untitled'
  const status = statusOf(data)
  return (
    <>
      {title}
      {status && (
        <Box component="span" sx={{ ml: 0.5, px: 0.5, borderRadius: 0.5, fontSize: '0.8em', bgcolor: 'action.selected', color: 'text.secondary' }} data-chip-status>
          {status}
        </Box>
      )}
    </>
  )
}

function ChipView({ node, selected }: NodeViewProps) {
  const attrs = node.attrs as ChipAttrs
  const Icon = attrs.kind === 'user' ? PersonIcon : attrs.kind === 'date' ? EventIcon : attrs.entity === 'docsPage' ? DescriptionIcon : LinkIcon
  return (
    <NodeViewWrapper as="span" className="rt-chip" data-chip={attrs.kind} data-chip-id={attrs.id ?? attrs.date ?? ''}
      style={{ outline: selected ? '2px solid var(--mui-palette-primary-main, Highlight)' : undefined }}>
      <Icon sx={{ fontSize: '1em', verticalAlign: '-0.15em', mr: 0.25 }} />
      {attrs.kind === 'record' ? <LiveRecord attrs={attrs} /> : chipText(attrs).replace(/^@/, '')}
    </NodeViewWrapper>
  )
}

export const Chip = Node.create({
  name: 'chip',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  addAttributes: () => ({
    kind: { default: 'record' },
    entity: { default: null },
    id: { default: null },
    label: { default: null },
    date: { default: null },
  }),
  parseHTML: () => [{ tag: 'span[data-chip]' }],
  renderHTML: ({ node, HTMLAttributes }) => ['span', mergeAttributes(HTMLAttributes, { 'data-chip': String(node.attrs.kind ?? ''), class: 'rt-chip' }), chipText(node.attrs as ChipAttrs)],
  addNodeView: () => ReactNodeViewRenderer(ChipView, { as: 'span' }),
})
