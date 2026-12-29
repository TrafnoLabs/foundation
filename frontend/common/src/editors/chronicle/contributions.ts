import { lazy } from 'react'
import { extensions } from '../../workbench/extensions/index.ts'
import { editors, subjectOpeners } from '../../workbench/points.ts'
import { Chronicle } from '../../services/Chronicle.ts'
import { ChronicleObject } from './ChronicleObject.ts'

extensions.contribute(editors, {
  id: 'chronicle',
  source: 'chronicle',
  name: 'Chronicle',
  component: lazy(() => import('./ChronicleEditor.tsx')),
})

// workbench:chronicle/<id>: a Chronicle entry (forge 77g-3: the links of what
// a connected program finds)
extensions.contribute(subjectOpeners, {
  id: 'chronicle',
  source: 'chronicle',
  open: async (registry, id) => {
    const { entry } = await Chronicle.get(id)
    registry.edit(new ChronicleObject({ id, title: entry?.title }))
  },
})
