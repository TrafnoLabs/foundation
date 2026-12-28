// app.preview (forge 97c-2): while it is on a page beside an app, a branch
// of that app is shown next to the app as it is, at the same page. It is a
// button that hides it and brings it back; a new branch is shown at once.

import { useEffect, useState } from 'react'
import { Button } from '@mui/material'
import CompareIcon from '@mui/icons-material/Compare'
import type { RendererProps } from '../../points.ts'
import { useUiHost } from '../../UiHostContext.ts'

const str = (v: unknown) => (typeof v === 'string' ? v : '')

export function AppPreview({ props }: RendererProps) {
  const { preview } = useUiHost()
  const app = str(props.app)
  const branch = str(props.branch)
  const route = str(props.route)
  // Hidden is of the branch it was pressed at
  const [hidden, setHidden] = useState('')
  const shown = !!branch && hidden !== branch
  useEffect(() => {
    if (!preview || !shown || !app) return
    preview({ app, branch, route })
    return () => preview(undefined)
  }, [preview, app, branch, route, shown])
  if (!preview || !app || !branch) return null
  return (
    <Button size="small" startIcon={<CompareIcon />} onClick={() => setHidden(shown ? branch : '')}>
      {shown ? 'Hide how it will be' : 'Show how it will be'}
    </Button>
  )
}
