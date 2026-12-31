import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography, useMediaQuery, type Theme } from '@mui/material'
import MarkdownText from '../../components/markdown/MarkdownText.tsx'
import type { Agreement } from '../../services/Identity.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

// AgreementDialog shows the license agreement to read again, and when the
// person accepted it (forge 88n), both from Identity.agreement().
export function AgreementDialog({ agreement, acceptedAt, onClose }: { agreement: Agreement; acceptedAt?: string; onClose: () => void }) {
  const compact = useMediaQuery((t: Theme) => t.breakpoints.down('sm'))
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="md" fullScreen={compact} aria-labelledby="agreement-again">
      <DialogTitle id="agreement-again">{agreement.title}</DialogTitle>
      <DialogContent dividers tabIndex={0}>
        <MarkdownText text={agreement.text} />
      </DialogContent>
      <DialogActions sx={{ px: 3 }}>
        {acceptedAt && <Typography variant="body2" color="text.secondary" sx={{ mr: 'auto' }}>You accepted it <TimeStamp value={acceptedAt} variant="body2" /></Typography>}
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  )
}
