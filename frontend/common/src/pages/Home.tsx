import { Navigate } from 'react-router'

// There is no home page yet, so it goes on to the workbench, which asks for
// a sign-in when one is needed
function Home() {
  return <Navigate to="/workbench" replace />
}

export default Home
