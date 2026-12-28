import { lazy } from 'react'
import { extensions } from '../../workbench/extensions/index.ts'
import { editors } from '../../workbench/points.ts'

extensions.contribute(editors, {
  id: 'sheet',
  source: 'kb',
  name: 'Spreadsheet',
  component: lazy(() => import('./SheetEditor.tsx')),
})
