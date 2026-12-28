import { useEffect, useState } from 'react'
import {
  Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, FormControlLabel, Stack, Switch, TextField,
} from '@mui/material'
import { said } from '../file/view.ts'
import { Volume, type QuoteScanResponse, type ScanRule } from '../../services/Volume.ts'

const pagesText = (n: number) => (n === 1 ? '1 page' : `${n} pages`)

// What having a model read a PDF's scanned pages may cost, before anyone
// pays for it (forge 84c-2)
export function ReadScan({ name, path, onClose, onRead }: {
  name: string // with its extension
  path: readonly string[]
  onClose: () => void
  onRead: () => void
}) {
  const [quote, setQuote] = useState<QuoteScanResponse>()
  const [problem, setProblem] = useState<string>()
  const key = JSON.stringify(path)
  useEffect(() => {
    let current = true
    Volume.quoteScan(JSON.parse(key) as string[])
      .then((q) => current && setQuote(q))
      .catch((err: unknown) => current && setProblem(said(err)))
    return () => {
      current = false
    }
  }, [key])
  const refused = problem ?? quote?.refused
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{`Read the scan “${name}”?`}</DialogTitle>
      <DialogContent>
        {!quote && !problem && <Stack sx={{ alignItems: 'center', p: 2 }}><CircularProgress size={28} aria-label="Working out what it may cost" /></Stack>}
        {refused && <Alert severity="warning">{refused}</Alert>}
        {quote && !refused && (
          <Stack spacing={2}>
            <DialogContentText>
              {quote.pages === 1 ? '1 page has' : `${quote.pages} pages have`} no text a computer can read. {quote.model} looks at a picture of each
              and writes down what it says, so that chat can find it and quote it.
            </DialogContentText>
            <DialogContentText color="text.primary">
              It costs you <strong>at most {quote.most}</strong>, and usually far less.
            </DialogContentText>
            <DialogContentText>
              A model can misread a word or a number, so what is quoted from these pages says that it was read from a scan. You can stop at any time;
              pages already read are kept.
            </DialogContentText>
            {!!quote.rest && <Alert severity="info">{`The file has ${pagesText(quote.rest)} more. You can have them read after these.`}</Alert>}
            {quote.short && <Alert severity="warning">Your AI credits may run out before the last page. It stops then, and can go on later.</Alert>}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{refused ? 'Close' : 'Cancel'}</Button>
        {!refused && <Button variant="contained" disabled={!quote} onClick={onRead}>{quote ? `Read ${pagesText(quote.pages)}` : 'Read'}</Button>}
      </DialogActions>
    </Dialog>
  )
}

const usual = 200

// Whether a Volume's scans are read as they arrive, and how many pages a month
export function ScanSettings({ name, rule, onClose, onSave }: {
  name: string
  rule?: ScanRule
  onClose: () => void
  onSave: (pages?: number) => void
}) {
  const [on, setOn] = useState(!!rule)
  const [pages, setPages] = useState(String(rule?.pages ?? usual))
  const most = Number(pages)
  const bad = on && !(Number.isInteger(most) && most >= 1 && most <= 100_000)
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{`Scanned files in “${name}”`}</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          <FormControlLabel control={<Switch checked={on} onChange={(e) => setOn(e.target.checked)} />} label="Read scans as they arrive" />
          <DialogContentText>
            An AI model reads each scanned PDF added from now on, without asking first. It is paid for like your own chats, whoever adds the file.
            Files that are here already wait for you to ask.
          </DialogContentText>
          {on && (
            <TextField
              label="At most this many pages a month" value={pages} onChange={(e) => setPages(e.target.value)} error={bad}
              slotProps={{ htmlInput: { inputMode: 'numeric' } }}
              helperText={bad ? 'A whole number from 1 to 100,000' : `${rule ? `${rule.read} read this month. ` : ''}A file that does not fit in what is left waits for you to ask.`}
            />
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={bad} onClick={() => onSave(on ? most : undefined)}>Save</Button>
      </DialogActions>
    </Dialog>
  )
}
