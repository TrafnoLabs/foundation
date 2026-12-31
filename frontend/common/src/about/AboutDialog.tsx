// About Axiom, from the account menu (forge 89m): the version, who makes it,
// and what to send along when asking for help.

import { useEffect, useState } from 'react'
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Link, Stack, Typography } from '@mui/material'
import { newerBuild, textOf } from '../maintenance/staleBuild.ts'
import { buildOf, copyright, details, developer, links, versionText } from './about.ts'

function AboutDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth aria-labelledby="about-title">
      <About onClose={onClose} />
    </Dialog>
  )
}

// Mounted only while the dialog is open, so each opening asks afresh
function About({ onClose }: { onClose: () => void }) {
  const [build] = useState(() => buildOf(document))
  const [newer, setNewer] = useState<string>() // the version served now, '' when it names none
  const [said, setSaid] = useState('')

  useEffect(() => {
    let gone = false
    void newerBuild().then((version) => {
      if (!gone) setNewer(version)
    })
    return () => {
      gone = true
    }
  }, [])

  const copy = () => {
    const text = details(build, window.location.origin, navigator.userAgent)
    // Without HTTPS a browser has no clipboard at all
    const copied = navigator.clipboard?.writeText(text) ?? Promise.reject(new Error('no clipboard'))
    copied.then(() => setSaid('Copied'), () => setSaid('This browser does not let the page copy'))
  }
  const facts: [string, string][] = [
    ['Version', versionText(build)],
    ...(build.built ? [['Released', build.built.toLocaleDateString(undefined, { dateStyle: 'long' })] as [string, string]] : []),
    ['Server', window.location.host],
  ]

  return (
    <>
      <DialogTitle id="about-title" sx={{ display: 'flex', alignItems: 'center', gap: 2 }}>
        <Box component="img" src="/favicon.svg" alt="" sx={{ width: 48, height: 48 }} />
        About Axiom
      </DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          <Typography>One workspace to build, grow and run your business.</Typography>
          <Box component="dl" sx={{ m: 0, display: 'grid', gridTemplateColumns: 'auto 1fr', columnGap: 3, rowGap: 0.5 }}>
            {facts.map(([name, value]) => (
              <Box key={name} sx={{ display: 'contents' }}>
                <Typography component="dt" color="text.secondary">{name}</Typography>
                <Typography component="dd" sx={{ m: 0, overflowWrap: 'anywhere' }}>{value}</Typography>
              </Box>
            ))}
          </Box>
          {newer !== undefined && (
            <Alert severity="info" action={<Button color="inherit" onClick={() => window.location.reload()}>Reload</Button>}>
              {textOf(newer, false)}
            </Alert>
          )}
          <Box>
            <Typography>
              Developed by {developer.name}, <Link href={developer.href} target="_blank" rel="noopener noreferrer">{developer.site}</Link>
            </Typography>
            {links.map((l) => (
              <Typography key={l.href}>
                <Link href={l.href} target="_blank" rel="noopener noreferrer">{l.label}</Link>
              </Typography>
            ))}
          </Box>
          <Typography variant="body2" color="text.secondary">{copyright(build, new Date())}</Typography>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Typography variant="body2" color="text.secondary" role="status">{said}</Typography>
        <Button onClick={copy}>Copy details</Button>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </>
  )
}

export default AboutDialog
