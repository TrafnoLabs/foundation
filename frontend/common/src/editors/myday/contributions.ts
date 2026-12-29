import TodayIcon from '@mui/icons-material/Today'
import { lazy } from 'react'
import { MyDayObject } from './MyDayObject.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { commands, editors } from '../../workbench/points.ts'

extensions.contribute(editors, {
  id: 'myday',
  source: 'myday',
  name: 'My day',
  restorable: true,
  component: lazy(() => import('./MyDayEditor.tsx')),
})

extensions.contribute(commands, {
  id: 'open-myday',
  source: 'myday',
  order: 95,
  title: 'My day',
  icon: TodayIcon,
  section: 'Top of the menu', // topId: always in sight, above Favorites
  run: ({ registry }) => registry.edit(new MyDayObject()),
})
