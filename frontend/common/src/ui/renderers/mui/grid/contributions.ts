// mui.editableGrid's renderer (forge 55g-2), in its own contributions so the
// shared renderer list is left alone
import { lazy } from 'react'
import { extensions } from '../../../../workbench/extensions/index.ts'
import { renderers } from '../../../points.ts'

extensions.contribute(renderers, { id: 'mui.editableGrid', source: 'ui', component: lazy(() => import('./EditableGrid.tsx')) })
