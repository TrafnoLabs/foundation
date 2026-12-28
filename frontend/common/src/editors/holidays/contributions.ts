import EventBusyIcon from '@mui/icons-material/EventBusy'
import { lazy } from 'react'
import { HolidaysObject } from './HolidaysObject.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { commands, editors } from '../../workbench/points.ts'
import { canIn } from '../../session/permissions.ts'
import { holidayResource } from '../../people/usePeople.ts'

extensions.contribute(editors, {
  id: 'holidays',
  source: 'people',
  name: 'Holidays',
  component: lazy(() => import('./HolidaysEditor.tsx')),
})

extensions.contribute(commands, {
  id: 'open-holidays',
  source: 'people',
  order: 525,
  title: 'Holidays',
  icon: EventBusyIcon,
  section: 'Administration',
  when: (ctx) => canIn(ctx, 'record.create', holidayResource(String(ctx.tenantId ?? ''))),
  run: ({ registry }) => registry.edit(new HolidaysObject()),
})
