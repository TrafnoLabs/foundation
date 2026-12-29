import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import Connect from '@foundation/common/pages/Connect.tsx'
import Home from '@foundation/common/pages/Home.tsx'
import Invite from '@foundation/common/pages/Invite.tsx'
import Login from '@foundation/common/pages/Login.tsx'
import Leaving from '@foundation/common/pages/Leaving.tsx'
import Lost from '@foundation/common/pages/Lost.tsx'
import Workbench from '@foundation/common/pages/workbench/Workbench.tsx'
import ThemeHost from '@foundation/common/theme/ThemeHost.tsx'
import SealedGate from '@foundation/common/session/SealedGate.tsx'
import RequireSession from '@foundation/common/session/RequireSession.tsx'

function App() {
  return (
    <ThemeHost>
      <SealedGate>
        <BrowserRouter>
          <Routes>
            <Route path="/" element={<Navigate to="/home" replace />} />
            <Route path="/home" element={<Home />} />
            <Route path="/login" element={<Login />} />
            <Route path="/setup" element={<Login setup />} />
            <Route path="/invite" element={<Invite />} />
            <Route path="/lost" element={<Lost />} />
            <Route path="/leaving" element={<Leaving />} />
            <Route
              path="/connect"
              element={
                <RequireSession>
                  <Connect />
                </RequireSession>
              }
            />
            <Route
              path="/workbench"
              element={
                <RequireSession>
                  <Workbench />
                </RequireSession>
              }
            />
          </Routes>
        </BrowserRouter>
      </SealedGate>
    </ThemeHost>
  )
}

export default App
