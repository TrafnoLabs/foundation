import CopyToDialog from './CopyToDialog.tsx'
import { copyToDone, useWanted } from './copyTo.ts'

// Draws Copy to… wherever in the workbench it is asked for
export default function CopyTo() {
  const wanted = useWanted()
  return wanted ? <CopyToDialog key={`${wanted.kind}:${wanted.id}`} {...wanted} onClose={copyToDone} /> : null
}
