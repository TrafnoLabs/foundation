// Tools in the browser (documentation/Tools.md, WorkbenchContext.md):
// the conversation's Tools switch and the client tools the model may call
import BuildIcon from '@mui/icons-material/Build'
import { lazy } from 'react'
import { chatClientTools, chatContextSettings } from '../editors/chat/points.ts'
import { ChronicleObject } from '../editors/chronicle/ChronicleObject.ts'
import { openMarkdownAt } from '../editors/markdown/openMarkdown.ts'
import { extensions } from '../workbench/extensions/index.ts'
import { openWorkbenchLink } from '../workbench/links.ts'
import ToolsControl from './ToolsControl.tsx'

extensions.contribute(chatContextSettings, {
  id: 'tools',
  source: 'tools',
  order: 300,
  title: 'Tools',
  icon: BuildIcon,
  Control: ToolsControl,
})

extensions.contribute(chatClientTools, {
  id: 'workbench.getState',
  source: 'tools',
  order: 100,
  title: 'Look at the workbench',
  description:
    'Returns what the user has open in their workbench: every editor tab with what it edits and its selection, the focus order, and the subjects recently viewed or edited. Give a tab to get only that editor. Use it when the workspace summary you were given is not enough.',
  input: { type: 'object', properties: { tab: { type: 'string', description: 'An editor tab, e.g. markdown:123' } } },
  effect: 'read',
  run: (args, { store, tabId }) => {
    const state = store.getState()
    if (typeof args.tab === 'string' && args.tab) {
      const editor = state.editors.find((e) => e.tab === args.tab)
      if (!editor) throw new Error(`there is no open tab ${args.tab}`)
      return { editor, focused: state.focused === editor.tab }
    }
    return { chatTab: tabId, editors: state.editors, focused: state.focused, focusOrder: state.focusOrder.slice(0, 10), recent: state.recent }
  },
})

extensions.contribute(chatClientTools, {
  id: 'workbench.open',
  source: 'tools',
  order: 110,
  title: 'Open in the workbench',
  description:
    'Shows something to the user in their workbench: focuses an open editor tab, opens a Volume file (optionally selecting lines, or at a page of a PDF), opens a Chronicle entry, or opens a part at a workbench: link (an app, prefab, blueprint or entity type, e.g. workbench:prefab/contactCard?node=root/save). Give exactly one of tab, path, chronicleId or link.',
  input: {
    type: 'object',
    properties: {
      tab: { type: 'string', description: 'An open editor tab to focus, from the workspace or workbench.getState' },
      path: { type: 'string', description: 'A Volume file, e.g. veritas/notes.md' },
      startLine: { type: 'integer', minimum: 1 },
      endLine: { type: 'integer', minimum: 1 },
      page: { type: 'integer', minimum: 1, description: 'A page of a PDF, in place of lines' },
      chronicleId: { type: 'string', description: 'A Chronicle entry id' },
      title: { type: 'string', description: "The entry's title, for its tab" },
      link: { type: 'string', description: 'A workbench: link, workbench:<type>/<id>?<where>, as in your summaries' },
    },
  },
  effect: 'ui',
  run: async (args, { registry }) => {
    if (typeof args.tab === 'string' && args.tab) {
      if (!registry.focus(args.tab)) throw new Error(`there is no open tab ${args.tab}`)
      return { focused: args.tab }
    }
    if (typeof args.path === 'string' && args.path) {
      if (/\.docx$/i.test(args.path)) throw new Error('a Word file cannot be shown in the workbench: cite it instead')
      const start = typeof args.startLine === 'number' ? args.startLine : undefined
      const end = typeof args.endLine === 'number' ? args.endLine : start
      await openMarkdownAt(registry, args.path, start ? [start, end ?? start] : undefined, typeof args.page === 'number' ? { page: args.page } : {})
      return { opened: args.path }
    }
    if (typeof args.chronicleId === 'string' && args.chronicleId) {
      registry.edit(new ChronicleObject({ id: args.chronicleId, title: typeof args.title === 'string' ? args.title : 'Chronicle' }))
      return { opened: args.chronicleId }
    }
    if (typeof args.link === 'string' && args.link) {
      if (!(await openWorkbenchLink(registry, args.link))) throw new Error(`nothing here opens ${args.link}`)
      return { opened: args.link }
    }
    throw new Error('give one of tab, path, chronicleId or link')
  },
})

extensions.contribute(chatClientTools, {
  id: 'chat.askChoice',
  source: 'tools',
  order: 120,
  title: 'Ask you to choose',
  description:
    'Asks the user to pick one of a few candidates, shown as buttons, when what they mean is ambiguous (two people or files could be meant). They may type something else instead. Returns the choice (with its value and subject) or their text.',
  input: {
    type: 'object',
    properties: {
      question: { type: 'string', minLength: 1 },
      choices: {
        type: 'array',
        minItems: 2,
        maxItems: 8,
        items: {
          type: 'object',
          properties: {
            label: { type: 'string', minLength: 1 },
            value: { type: 'string', description: 'What to hand back, such as an id; the label when absent' },
            subject: { type: 'object', description: 'A workbench subject, {type, id, label}' },
          },
          required: ['label'],
        },
      },
    },
    required: ['question', 'choices'],
  },
  effect: 'ui',
  Card: lazy(() => import('./AskChoiceCard.tsx')),
})

// Several questions asked together, once, in a dialog (forge 15g): the
// Agent Builder's, with the values a person marked to ask each run
extensions.contribute(chatClientTools, {
  id: 'chat.askForm',
  source: 'tools',
  order: 125,
  title: 'Ask you a few questions',
  description:
    'Asks the user several questions at once, in one dialog, instead of one at a time: each a choice among options (they may type something else) or a text answer, with a default filled in. Use it when you need more than one answer before you can go on. Returns {answers: {<question id>: answer}} or {cancelled: true}.',
  input: {
    type: 'object',
    properties: {
      title: { type: 'string', description: 'What the questions are for, as the dialog title' },
      questions: {
        type: 'array',
        minItems: 1,
        maxItems: 12,
        items: {
          type: 'object',
          properties: {
            id: { type: 'string', description: 'The key of its answer' },
            question: { type: 'string', minLength: 1 },
            kind: { type: 'string', enum: ['text', 'choice'] },
            choices: {
              type: 'array',
              items: { type: 'object', properties: { label: { type: 'string' }, value: { type: 'string' } }, required: ['label'] },
            },
            default: { type: 'string', description: 'The answer filled in' },
            help: { type: 'string', description: 'A line under the question' },
          },
          required: ['id', 'question'],
        },
      },
    },
    required: ['questions'],
  },
  effect: 'ui',
  Card: lazy(() => import('./AskFormCard.tsx')),
})
