import ArticleIcon from '@mui/icons-material/Article'
import DescriptionIcon from '@mui/icons-material/Description'
import PictureAsPdfIcon from '@mui/icons-material/PictureAsPdf'
import TableChartIcon from '@mui/icons-material/TableChart'

const icons: Record<string, typeof DescriptionIcon> = { pdf: PictureAsPdfIcon, word: ArticleIcon, sheet: TableChartIcon }

// The icon of a kind of file in a Library
export default function FileIcon({ type, fontSize }: { type: string; fontSize?: 'small' }) {
  const Icon = icons[type] ?? DescriptionIcon
  return <Icon fontSize={fontSize} />
}
