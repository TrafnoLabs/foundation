// The files of Nexus messages (forge 68v): one place for their addresses.
// A guest's client has routes of its own, and a tab of another tenant (a
// global space) names it, since a message's files are kept with it.

import { API_BASE, http } from './http/client.ts'
import type { FileRef, UploadFileResponse } from './Records.ts'
import { filePages, type FilePages } from './filePages.ts'
import { filePath, libraryFilesPath, libraryPicturePath, readPath } from './messageFilePath.ts'

let guest = false

// What a card says of a book, and of how far its reader is
export interface BookAbout {
  title: string
  author?: string
  cover: boolean
  started: boolean
  percent: number
  adult?: boolean // its author marked it as for adults (forge 81n-3)
}

export const MessageFiles = {
  // The guest client says so once, at start
  configure(options: { guest: boolean }) {
    guest = options.guest
  },
  url(tenant: string | undefined, message: string, file: string): string {
    return API_BASE + filePath(guest, tenant, message, file)
  },
  // A picture beside a file of a space's library (forge 170j-11)
  libraryPicture(tenant: string | undefined, at: { space: string; volume: string; path: string }, href: string): string | undefined {
    const path = libraryPicturePath(guest, tenant, at, href)
    return path && API_BASE + path
  },
  // What shows a PDF or Word file of a space's library (forge 84c-3)
  libraryFile(tenant: string | undefined, at: { space: string; volume: string; path: string }): FilePages {
    return filePages(libraryFilesPath(guest, tenant, at.space, at.volume), at.path)
  },
  // Where an EPUB file is read (forge 81n-1), on pages drawn by the server
  readPath(tenant: string | undefined, message: string, file: string): string {
    return readPath(guest, tenant, message, file)
  },
  // Where a book shared in a channel is read (forge 81n-2)
  sharedPath(tenant: string | undefined, book: string): string {
    return readPath(guest, tenant, 'book', book)
  },
  pageUrl(path: string): string {
    return API_BASE + path
  },
  async about(path: string): Promise<BookAbout> {
    return (await http.get<BookAbout>(path + '/about')).data
  },
  // Uploads a file for a message in channel; the message then posted holds
  // the reference it gives. progress is told from 0 to 1.
  async upload(tenant: string | undefined, channel: string, file: File, progress?: (done: number) => void): Promise<FileRef> {
    const form = new FormData()
    form.append('channel', channel)
    form.append('file', file)
    const response = await http.post<UploadFileResponse>(filePath(guest, tenant, 'upload'), form, {
      headers: { 'Content-Type': 'multipart/form-data' },
      onUploadProgress: (e) => progress?.(e.total ? e.loaded / e.total : 0),
    })
    return response.data.file!
  },
}
