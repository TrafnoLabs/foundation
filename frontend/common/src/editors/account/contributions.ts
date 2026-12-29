import { lazy } from 'react'
import { AccountObject } from './AccountObject.ts'
import { showAccount } from './showAccount.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { editors, subjectOpeners } from '../../workbench/points.ts'

// Opened from the account menu at the bottom of the side bar
extensions.contribute(editors, {
  id: 'account',
  source: 'identity',
  name: 'Account',
  component: lazy(() => import('./AccountEditor.tsx')),
})

// workbench:account/<tab>: one's own account, at a tab such as ai
extensions.contribute(subjectOpeners, {
  id: 'account',
  source: 'identity',
  open: (registry, id) => {
    registry.edit(new AccountObject())
    showAccount(id)
  },
})
