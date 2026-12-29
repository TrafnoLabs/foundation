import HowToRegIcon from '@mui/icons-material/HowToReg'
import { lazy } from 'react'
import { SignUpsObject } from './SignUpsObject.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { commands, editors } from '../../workbench/points.ts'
import { canIn } from '../../session/permissions.ts'

extensions.contribute(editors, {
  id: 'signups',
  source: 'signup',
  name: 'Sign-ups',
  component: lazy(() => import('./SignUpsEditor.tsx')),
})

extensions.contribute(commands, {
  id: 'open-signups',
  source: 'signup',
  order: 525,
  title: 'Sign-ups',
  icon: HowToRegIcon,
  section: 'Administration',
  when: (ctx) => canIn(ctx, 'signup.manage', 'app'),
  run: ({ registry }) => registry.edit(new SignUpsObject()),
})
