// The documentation's page on registering Axiom with an OAuth provider (forge
// 099-102), as a link beside the sign-in. It is read in a dialog over the
// form, which is often in one itself: a tab would open behind that, and what
// was typed would be lost by closing it. Nothing is drawn where the server
// has no such page.

import { useState } from 'react'
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Link } from '@mui/material'
import MarkdownText from '../../../components/markdown/MarkdownText.tsx'
import { useCompact } from '../../compact.ts'
import { useQuery } from '../../../live/useQuery.ts'
import type { SignInGuideResult } from '../../../services/Connectors.ts'

export function SignInGuide({ provider }: { provider: string }) {
  const [open, setOpen] = useState(false)
  const compact = useCompact()
  const guide = useQuery<SignInGuideResult>('connectors.signInGuide', { provider }).data?.guide
  if (!guide) return null
  return (
    <Box>
      <Link component="button" type="button" variant="body2" onClick={() => setOpen(true)}>
        {guide.title}
      </Link>
      <Dialog open={open} onClose={() => setOpen(false)} maxWidth="md" fullWidth fullScreen={compact}>
        <DialogTitle>{guide.title}</DialogTitle>
        <DialogContent>
          <MarkdownText text={guide.text} />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpen(false)}>Close</Button>
        </DialogActions>
      </Dialog>
    </Box>
  )
}
