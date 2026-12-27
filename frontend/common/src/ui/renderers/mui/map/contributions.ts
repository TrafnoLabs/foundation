// map.canvas's renderer (forge 81b-5), in its own contributions so the
// shared renderer list is left alone
import { lazy } from 'react'
import { extensions } from '../../../../workbench/extensions/index.ts'
import { renderers } from '../../../points.ts'

extensions.contribute(renderers, { id: 'map.canvas', source: 'ui', component: lazy(() => import('./MapCanvas.tsx')) })
