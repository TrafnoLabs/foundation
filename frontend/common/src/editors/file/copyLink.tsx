import LinkIcon from '@mui/icons-material/Link'
import type { ToolbarItem } from './view.ts'

// The toolbar's button that copies a link; tell says how it went
export function copyLink(title: string, link: () => string, tell: (note: string) => void): ToolbarItem {
  return {
    title,
    icon: <LinkIcon fontSize="small" />,
    does: () => {
      navigator.clipboard?.writeText(link()).then(
        () => tell('Link copied. Paste it in a page, a message or the chat.'),
        () => tell('The link could not be copied.'),
      )
    },
  }
}
