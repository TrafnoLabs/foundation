import FolderCopyIcon from '@mui/icons-material/FolderCopy'
import { lazy } from 'react'
import { FilesObject } from './FilesObject.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { commands, editors } from '../../workbench/points.ts'

extensions.contribute(editors, {
  id: 'files',
  source: 'kb',
  name: 'Files',
  restorable: true,
  component: lazy(() => import('./FilesEditor.tsx')),
})

extensions.contribute(commands, {
  id: 'open-files',
  source: 'kb',
  order: 100,
  title: 'Files',
  icon: FolderCopyIcon,
  section: 'Apps', // in sight without Advanced (forge 89n)
  run: ({ registry }) => registry.edit(new FilesObject()),
})
