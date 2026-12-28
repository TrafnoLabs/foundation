import { Volume } from '../../services/Volume.ts'

export function downloadFile(path: readonly string[], type: string) {
  const a = document.createElement('a')
  a.href = Volume.fileUrl(path, type)
  a.download = ''
  a.click()
}
