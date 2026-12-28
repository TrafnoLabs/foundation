// Excel files, read and written by the server (forge 80a-4). It keeps
// nothing of either: what a Book means is worked out in sheets/book.ts.

import { http, ServiceError, type ResponseStatus } from './http/client.ts'
import type { Book } from '../sheets/book.ts'

export const Sheets = {
  async readExcel(file: Blob): Promise<Book> {
    const response = await http.post<Book>('/sheets/excel/read', file, { headers: { 'Content-Type': 'application/octet-stream' }, capture: false })
    return response.data
  },

  async writeExcel(book: Book): Promise<Blob> {
    const response = await http.post<Blob>('/sheets/excel/write', book, { responseType: 'blob', capture: false, validateStatus: () => true })
    if (response.status === 200) return response.data
    // why not is said in JSON, which came as bytes too
    const said = await response.data.text().then((t) => JSON.parse(t) as ResponseStatus).catch((): ResponseStatus => ({}))
    throw new ServiceError(response.status, said.message ?? response.statusText, said.errorCode, response.config.traceId)
  },
}
