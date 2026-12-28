import MenuBookIcon from '@mui/icons-material/MenuBook'
import TravelExploreIcon from '@mui/icons-material/TravelExplore'
import { chatContextSettings } from '../editors/chat/points.ts'
import { extensions } from '../workbench/extensions/index.ts'
import GoogleControl from './GoogleControl.tsx'
import RagControl from './RagControl.tsx'

extensions.contribute(chatContextSettings, {
  id: 'rag',
  source: 'retrieval',
  order: 100,
  title: 'RAG Search',
  icon: MenuBookIcon,
  Control: RagControl,
})

// Answers from Google Search, for one conversation (forge 67d)
extensions.contribute(chatContextSettings, {
  id: 'google',
  source: 'retrieval',
  order: 105,
  title: 'Google answers',
  icon: TravelExploreIcon,
  Control: GoogleControl,
})
