import { lazy } from 'react'
import { fileTypes } from '../../services/Volume.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { editors, subjectOpeners } from '../../workbench/points.ts'
import { openMarkdownAt } from '../markdown/openMarkdown.ts'

extensions.contribute(editors, {
  id: 'file',
  source: 'kb',
  name: 'File',
  component: lazy(() => import('./FileEditor.tsx')),
  restorable: true,
})

// workbench:file/<path>?page=<n>: a file of a Volume by its path from the
// knowledge base root, at a page of a PDF (forge 84c-1)
extensions.contribute(subjectOpeners, {
  id: 'file',
  source: 'kb',
  open: (registry, path, at) => {
    if (!fileTypes.some((t) => path.endsWith(t.extension))) throw new Error(`cannot open ${path}`)
    const page = Number(at.page)
    return openMarkdownAt(registry, path, undefined, page > 0 ? { page } : {})
  },
})
