import { useEffect, useState } from 'react'
import { Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Typography, useMediaQuery, type Theme } from '@mui/material'
import MarkdownText from '../../components/markdown/MarkdownText.tsx'
import { Identity, type AgreementResponse } from '../../services/Identity.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

// AgreementDialog shows the license agreement to read again, and when the
// person accepted it (forge 88n).
export function AgreementDialog({ onClose }: { onClose: () => void }) {
  const compact = useMediaQuery((t: Theme) => t.breakpoints.down('sm'))
  const [got, setGot] = useState<AgreementResponse>()
  const [error, setError] = useState<string>()
  useEffect(() => {
    Identity.agreement().then(setGot, (err: Error) => setError(err.message))
  }, [])
  const agreement = got?.agreement
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="md" fullScreen={compact} aria-labelledby="agreement-again">
      <DialogTitle id="agreement-again">{agreement?.title ?? 'License agreement'}</DialogTitle>
      <DialogContent dividers tabIndex={0}>
        {error && <Alert severity="error">{error}</Alert>}
        {!got && !error && <CircularProgress size={24} aria-label="Loading the agreement" />}
        {got && !agreement && <Typography>This server has no license agreement.</Typography>}
        {agreement && <MarkdownText text={agreement.text} />}
      </DialogContent>
      <DialogActions sx={{ px: 3 }}>
        {got?.acceptedAt && <Typography variant="body2" color="text.secondary" sx={{ mr: 'auto' }}>You accepted it <TimeStamp value={got.acceptedAt} variant="body2" /></Typography>}
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  )
}
