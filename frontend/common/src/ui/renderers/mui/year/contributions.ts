// mui.yearCalendar's renderer (forge 83a-2)
import { lazy } from 'react'
import { extensions } from '../../../../workbench/extensions/index.ts'
import { renderers } from '../../../points.ts'

extensions.contribute(renderers, { id: 'mui.yearCalendar', source: 'ui', component: lazy(() => import('./YearCalendar.tsx')) })
