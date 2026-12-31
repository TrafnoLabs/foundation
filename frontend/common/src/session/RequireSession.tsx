import { useEffect, useState, type ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router'
import { Box, CircularProgress } from '@mui/material'
import { session, useSession } from './session.ts'
import { AgreementGate } from './agreement/AgreementGate.tsx'
import { LostNotice } from './secondStep/LostNotice.tsx'
import { SecondStepHost } from './secondStep/SecondStepHost.tsx'
import { startLogForwarding } from '../logging/forwarder.ts'
import { startVitals } from '../logging/vitalsSender.ts'

// Renders children once there is a session (or no sign-in is required), and
// sends the browser to /login otherwise, coming back here afterwards. Whoever
// has the license agreement to accept (forge 88n) sees nothing before that; a
// page that was open already stays as it is beneath, with what was typed.
function RequireSession({ children }: { children: ReactNode }) {
  const s = useSession()
  const location = useLocation()

  useEffect(() => {
    if (session.get().status === 'loading') void session.load()
  }, [])
  const ready = s.status === 'singleUser' || (s.status === 'signedIn' && !s.account?.agreement)
  const [shown, setShown] = useState(ready)
  if (ready && !shown) setShown(true)
  if (s.status === 'signedOut' && shown) setShown(false)

  // Records from the forwarding level up go to the server's log storage
  // too, and how long things took is counted there (forge 72e-2)
  useEffect(() => {
    if (ready) {
      startLogForwarding()
      startVitals()
    }
  }, [ready])

  if (s.status === 'loading') {
    return (
      <Box sx={{ display: 'grid', placeItems: 'center', height: '100vh' }}>
        <CircularProgress aria-label="Loading the session" />
      </Box>
    )
  }
  if (s.status === 'signedOut') {
    const next = location.pathname + location.search
    return <Navigate to={`/login?next=${encodeURIComponent(next)}`} replace />
  }
  return (
    <>
      {shown && children}
      <AgreementGate />
      <SecondStepHost />
      <LostNotice />
    </>
  )
}

export default RequireSession
