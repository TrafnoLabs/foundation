// What shows one PDF or Word file (forge 84c-3): the pages of a PDF, or a Word
// file's document, and where a cited passage is in it. A Volume's files and
// those of a space's library are shown by the same requests at other addresses.

import { API_BASE, http } from './http/client.ts'
import type { FindInPagesResponse, MarkPassageRequest, MarkPassageResponse, OpenPagesResponse, ReadDocumentResponse, ReadPageResponse } from './Volume.ts'

export interface FilePages {
  open(): Promise<OpenPagesResponse>
  readPage(page: number): Promise<ReadPageResponse>
  pictureUrl(page: number, width: number): string // of a page, at least width pixels wide
  find(query: string, signal?: AbortSignal): Promise<FindInPagesResponse>
  readDocument(): Promise<ReadDocumentResponse>
  mark(request: MarkPassageRequest): Promise<MarkPassageResponse>
}

// base is the path under the API that serves the file, and file its path
// there with its extension. A page's words and a document are not captured:
// they are content, and may be large.
export function filePages(base: string, file: string): FilePages {
  const at = (what: string, more = '') => `${base}/${what}?path=${encodeURIComponent(file)}${more}`
  return {
    open: async () => (await http.get<OpenPagesResponse>(at('pages'))).data,
    readPage: async (page) => (await http.get<ReadPageResponse>(at(`pages/${page}`), { capture: false })).data,
    pictureUrl: (page, width) => API_BASE + at(`pages/${page}/picture`, `&width=${Math.round(width)}`),
    find: async (query, signal) => (await http.get<FindInPagesResponse>(at('find', `&q=${encodeURIComponent(query)}`), { signal })).data,
    readDocument: async () => (await http.get<ReadDocumentResponse>(at('document'), { capture: false })).data,
    mark: async (request) => (await http.post<MarkPassageResponse>(at('passage'), request)).data,
  }
}
