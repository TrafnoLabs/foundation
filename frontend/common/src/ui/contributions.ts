import { lazy } from 'react'
import { session } from '../session/session.ts'
import { extensions } from '../workbench/extensions/index.ts'
import { loadEditorKinds } from './editorKinds.ts'
import { renderers } from './points.ts'
import { muiRenderers } from './renderers/mui/index.ts'
import { AppMenu } from './renderers/apps/AppMenu.tsx'
import { starterRenderers } from './renderers/record/index.tsx'
import { HtmlView } from './renderers/doc/HtmlView.tsx'
import { ChipsInput } from './renderers/doc/ChipsInput.tsx'
import { VariableInput } from './renderers/doc/VariableInput.tsx'
import { MuiVirtualGrid, MuiVirtualList } from './renderers/doc/Windowed.tsx'
import { ChatSources } from './renderers/doc/ChatSources.tsx'
import { ChatAttach } from './renderers/doc/ChatAttach.tsx'
import { SharedBook } from './renderers/doc/BookCard.tsx'
import { ChatAttachments } from './renderers/doc/ChatAttachments.tsx'
import { ChatText, ChatTextField } from './renderers/doc/ChatText.tsx'
import { ChatComposerView } from './renderers/doc/Composer.tsx'
import { TimeStampView } from './renderers/doc/TimeStampView.tsx'
import { AppPreview } from './renderers/apps/AppPreview.tsx'
import { FormFill } from './renderers/forms/FormFill.tsx'
import { FeedbackAction, FeedbackCrm, FeedbackStatusChip, FeedbackTicket, FeedbackTriageCard } from './renderers/feedback/Feedback.tsx'
import { MailDevices } from './renderers/mail/MailDevices.tsx'
import { MailCaution, MailMoves } from './renderers/mail/MailMoves.tsx'
import { PageLookView } from './renderers/mui/PageLook.tsx'
import { PeopleAwayView, PeopleCardView, PeopleNameView } from './renderers/doc/PeopleViews.tsx'

// The renderers of the primitives, by the server's component ids
// The content components (forge 07l)
const contentRenderers = { 'mui.htmlView': HtmlView, 'mui.chipsInput': ChipsInput, 'mui.variableInput': VariableInput, 'mui.virtualList': MuiVirtualList, 'mui.virtualGrid': MuiVirtualGrid, 'chat.sources': ChatSources, 'chat.text': ChatText, 'chat.textField': ChatTextField, 'chat.composer': ChatComposerView, 'chat.attach': ChatAttach, 'chat.attachments': ChatAttachments, 'time.stamp': TimeStampView, 'people.name': PeopleNameView, 'people.card': PeopleCardView, 'people.away': PeopleAwayView, 'form.fill': FormFill, 'feedback.action': FeedbackAction, 'feedback.crm': FeedbackCrm, 'feedback.ticket': FeedbackTicket, 'feedback.status': FeedbackStatusChip, 'feedback.triage': FeedbackTriageCard, 'mail.caution': MailCaution, 'mail.devices': MailDevices, 'mail.moves': MailMoves, 'theme.pageLook': PageLookView, 'chat.book': SharedBook }
for (const [id, component] of Object.entries({ ...muiRenderers, ...starterRenderers, ...contentRenderers })) {
  extensions.contribute(renderers, { id, source: 'ui', component })
}
extensions.contribute(renderers, { id: 'book.preview', source: 'ui', component: lazy(() => import('./renderers/doc/BookPreview.tsx')) })
extensions.contribute(renderers, { id: 'layout.flex', source: 'ui', component: lazy(() => import('./renderers/flexlayout/FlexLayout.tsx')) })
extensions.contribute(renderers, { id: 'doc.markdown', source: 'ui', component: lazy(() => import('./renderers/doc/DocMarkdown.tsx')) })
extensions.contribute(renderers, { id: 'doc.richText', source: 'ui', component: lazy(() => import('./renderers/doc/DocRichText.tsx')) })
extensions.contribute(renderers, { id: 'doc.file', source: 'ui', component: lazy(() => import('./renderers/doc/DocFile.tsx')) })
extensions.contribute(renderers, { id: 'doc.sheet', source: 'ui', component: lazy(() => import('./renderers/doc/DocSheet.tsx')) })
extensions.contribute(renderers, { id: 'doc.pinnedHeader', source: 'ui', component: lazy(() => import('./renderers/doc/PinnedHeader.tsx')) })
extensions.contribute(renderers, { id: 'guide.lesson', source: 'ui', component: lazy(() => import('./renderers/guides/GuideLesson.tsx')) })
extensions.contribute(renderers, { id: 'doc.blocks', source: 'ui', component: lazy(() => import('./renderers/doc/DocBlocks.tsx')) })
extensions.contribute(renderers, { id: 'app.panels', source: 'ui', component: lazy(() => import('./renderers/apps/AppPanels.tsx')) })
extensions.contribute(renderers, { id: 'app.menu', source: 'ui', component: AppMenu })
extensions.contribute(renderers, { id: 'app.preview', source: 'ui', component: AppPreview })
extensions.contribute(renderers, { id: 'graph.canvas', source: 'ui', component: lazy(() => import('./renderers/graph/GraphCanvas.tsx')) })

// The apps' editor kinds, followed once there is a session
let loaded = false
function loadWhenSignedIn() {
  const { status } = session.get()
  if (loaded || (status !== 'signedIn' && status !== 'singleUser')) return
  loaded = true
  loadEditorKinds()
}
session.subscribe(loadWhenSignedIn)
loadWhenSignedIn()
