import { useState } from 'react'
import { Alert, Box, Button, Checkbox, FormControlLabel, Stack, Typography } from '@mui/material'
import { codesText } from './code.ts'

// Recovery codes just made, shown this once (forge 88l-3): Done waits until
// the person says they kept them.
export default function RecoveryCodes({ codes, username, children, onDone }: { codes: string[]; username: string; children?: React.ReactNode; onDone: () => void }) {
  const [kept, setKept] = useState(false)
  const [said, setSaid] = useState('')
  const text = () => codesText(codes, location.host, username)

  const download = () => {
    const url = URL.createObjectURL(new Blob([text()], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'axiom-recovery-codes.txt'
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    setSaid('Downloaded')
  }
  // Printed from a frame of its own, so nothing else on the page is
  const print = () => {
    const frame = document.createElement('iframe')
    frame.style.cssText = 'position:fixed;width:0;height:0;border:0'
    document.body.append(frame)
    const doc = frame.contentDocument!
    const pre = doc.createElement('pre')
    pre.style.cssText = 'font: 14pt/1.6 monospace; white-space: pre-wrap'
    pre.textContent = text()
    doc.body.append(pre)
    frame.contentWindow!.addEventListener('afterprint', () => frame.remove())
    frame.contentWindow!.print()
  }

  return (
    <Stack spacing={2}>
      <Typography>
        Each of these recovery codes signs you in once when you do not have your phone or passkey. Keep them somewhere other than those: they are shown only now.
      </Typography>
      <Box component="ul" aria-label="Recovery codes" sx={{ m: 0, p: 2, listStyle: 'none', display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(210px, 1fr))', gap: 1, border: 1, borderColor: 'divider', borderRadius: 1, fontFamily: 'monospace' }}>
        {codes.map((c) => <li key={c}>{c}</li>)}
      </Box>
      <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1, alignItems: 'center' }}>
        <Button variant="outlined" onClick={() => void navigator.clipboard.writeText(text()).then(() => setSaid('Copied'), () => setSaid('This browser does not let the page copy: download them'))}>Copy</Button>
        <Button variant="outlined" onClick={download}>Download</Button>
        <Button variant="outlined" onClick={print}>Print</Button>
        <Typography variant="body2" color="text.secondary" role="status">{said}</Typography>
      </Stack>
      {children && <Alert severity="info">{children}</Alert>}
      <FormControlLabel control={<Checkbox checked={kept} onChange={(e) => setKept(e.target.checked)} />} label="I have kept these" />
      <Box>
        <Button variant="contained" disabled={!kept} onClick={onDone}>Done</Button>
      </Box>
    </Stack>
  )
}
