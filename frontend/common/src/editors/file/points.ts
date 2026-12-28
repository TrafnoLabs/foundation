import type { ComponentType } from 'react'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { defineExtensionPoint, type Contribution } from '../../workbench/extensions/index.ts'

// A PDF or Word file of a Volume that is shown
export interface ShownFile {
  path: readonly string[] // the folders from the knowledge base root, then its name without its extension
  type: string // 'pdf' or 'word'
  name: string // with its extension
}

// Something an app does with a file that is shown (forge 84c-3), such as
// making a page of it; a button beside Download
export interface FileActionContribution extends Contribution {
  title: string
  icon: ComponentType<{ fontSize?: 'small' | 'medium' }>
  types: readonly string[] // the types of file it is offered for
  doing?: string // shown while run works, such as 'Copying the file…'; what run throws is shown after it
  run: (ctx: { registry: EditorRegistry }, file: ShownFile) => void | Promise<void>
}

export const fileActions = defineExtensionPoint<FileActionContribution>(
  'file.action',
  'What can be done with a PDF or Word file that is shown, such as making an editable page of it',
)
