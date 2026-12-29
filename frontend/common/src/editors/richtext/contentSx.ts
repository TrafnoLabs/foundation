// How a document's content looks, shared by the editor (RichTextView) and
// the read-only view of a stored document (doc.richText's value), so that
// what was written reads as it did while it was written.

import type { Theme } from '@mui/material'
import { firstBlockIn, stylesCss, type ParagraphStyle } from './styles.ts'

export const contentSx = (theme: Theme, styles: readonly ParagraphStyle[]) => ({
  '& .ProseMirror': { outline: 'none', lineHeight: 1.6, ...stylesCss(styles) },
  // the page's own h1 and h2 (index.css) draw their letters close, for a title far larger than these
  '& .ProseMirror h1, & .ProseMirror h2, & .ProseMirror h3, & .ProseMirror h4': { fontFamily: theme.typography.h6.fontFamily, letterSpacing: theme.typography.h6.letterSpacing, wordSpacing: theme.typography.h6.wordSpacing },
  [firstBlockIn('.ProseMirror')]: { mt: 0 },
  '& .ProseMirror a': { color: 'primary.main' },
  '& .ProseMirror blockquote': { borderLeft: 3, borderColor: 'divider', pl: 2, ml: 0, color: 'text.secondary' },
  '& .ProseMirror pre': { bgcolor: 'action.hover', p: 1.5, borderRadius: 1, fontFamily: 'monospace', fontSize: '0.9em', overflowX: 'auto' },
  '& .ProseMirror code': { bgcolor: 'action.hover', borderRadius: 0.5, px: 0.5, fontFamily: 'monospace', fontSize: '0.9em' },
  '& .ProseMirror img': { maxWidth: '100%', height: 'auto' },
  '& .ProseMirror .rt-picture': { m: 0, my: 1.5, mx: 'auto', width: 'fit-content', maxWidth: '100%', textAlign: 'center' },
  '& .ProseMirror .rt-picture img': { display: 'block', maxHeight: '80vh', mx: 'auto' },
  '& .ProseMirror .rt-picture figcaption': { mt: 0.5, fontSize: '0.85em', color: 'text.secondary', fontStyle: 'italic' },
  '& .ProseMirror .rt-picture[data-place=left]': { float: 'left', maxWidth: '45%', mr: 2 },
  '& .ProseMirror .rt-picture[data-place=right]': { float: 'right', maxWidth: '45%', ml: 2 },
  '& .ProseMirror table': { borderCollapse: 'collapse', tableLayout: 'fixed', width: '100%', my: 1, overflow: 'hidden' },
  '& .ProseMirror td, & .ProseMirror th': { border: 1, borderColor: 'divider', p: 0.75, verticalAlign: 'top', position: 'relative', minWidth: 40 },
  '& .ProseMirror th': { bgcolor: 'action.hover', fontWeight: 600, textAlign: 'left' },
  '& .ProseMirror .rt-poem': { my: 1.5, pl: 3 },
  '& .ProseMirror .rt-poem p': { whiteSpace: 'pre-wrap', textAlign: 'left !important', hyphens: 'none', mb: 1.5 },
  '& .ProseMirror ul[data-type="taskList"]': { listStyle: 'none', pl: 0.5 },
  '& .ProseMirror ul[data-type="taskList"] li': { display: 'flex', gap: 1, alignItems: 'flex-start' },
  '& .ProseMirror ul[data-type="taskList"] li > div': { flex: 1 },
  '& .ProseMirror hr': { border: 0, borderTop: 1, borderColor: 'divider', my: 2 },
  '& .ProseMirror mark': { borderRadius: 0.5, px: 0.25 },
})
