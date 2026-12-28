import { Volume } from '../../services/Volume.ts'

// showFile shows a PDF in the browser's own viewer, at a page when one is
// given, and downloads a Word file
export function showFile(path: readonly string[], type: string, page?: number) {
  if (type === 'pdf') window.open(Volume.fileUrl(path, type, true) + (page ? `#page=${page}` : ''), '_blank', 'noopener')
  else downloadFile(path, type)
}

export function downloadFile(path: readonly string[], type: string) {
  const a = document.createElement('a')
  a.href = Volume.fileUrl(path, type)
  a.download = ''
  a.click()
}
