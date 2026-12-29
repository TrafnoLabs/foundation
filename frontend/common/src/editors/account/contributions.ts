import { lazy } from 'react'
import { extensions } from '../../workbench/extensions/index.ts'
import { editors, subjectOpeners } from '../../workbench/points.ts'
import { AccountObject } from './AccountObject.ts'
import { showAccountTab } from './showTab.ts'

// Opened from the account menu at the bottom of the side bar
extensions.contribute(editors, {
  id: 'account',
  source: 'identity',
  name: 'Account',
  component: lazy(() => import('./AccountEditor.tsx')),
})

// workbench:account/<tab>, such as where a copy of a tenant is downloaded
// (forge 88k-11)
extensions.contribute(subjectOpeners, {
  id: 'account',
  source: 'identity',
  open: (registry, id) => {
    showAccountTab(id)
    registry.edit(new AccountObject())
  },
})
