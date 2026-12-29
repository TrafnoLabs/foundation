// Client for the backend Volume REST handlers (backend/features/kb/rest/volumehandlers)

import { API_BASE, http, type ResponseStatus } from './http/client.ts'
import { filePages, type FilePages } from './filePages.ts'
import { sendPieces } from './http/pieces.ts'
import type { VolumePath } from './KnowledgeBase.ts'

export { ServiceError } from './http/client.ts'
export type { VolumePath } from './KnowledgeBase.ts'

// Wire DTOs mirroring backend/features/kb/rest/volumedto. uint64 IDs are
// strings, since a JavaScript number cannot hold every uint64.

export interface FolderEntry {
  name: string
  isVolume: boolean
  class?: DataClass // a Volume's data class
  closed?: boolean // closed to AI (forge 81c-1): no model is given anything in it
}

// How sensitive a Volume's files are (forge 64f-2): the model policy
// (ai.policy) keeps a class from the models its rule leaves out.
export type DataClass = 'public' | 'internal' | 'confidential' | 'mnpi'

export const dataClasses: { value: DataClass; label: string }[] = [
  { value: 'public', label: 'Public' },
  { value: 'internal', label: 'Internal' },
  { value: 'confidential', label: 'Confidential' },
  { value: 'mnpi', label: 'MNPI' },
]

export interface SetClassRequest {
  path: VolumePath // the Volume's folder
  class: DataClass
}

export interface SetClassResponse extends ResponseStatus {
}

// A managed Volume's deploy (forge 170j-6): the Volume holds exactly these
// files afterwards. Needs volume.deploy on app (a Super Administrator).
export interface DeployFile {
  path: string // a markdown file (.md) or a picture (.jpg, .png, .gif, .webp) in folders without '.'
  text?: string
  data?: string // a picture's bytes in base64
  hash?: string // or, when the Volume has it already, their SHA-256 (forge 170j-11)
}

export interface DeployRequest {
  name: string // the Volume's folder under managed/
  title?: string
  global?: boolean // the global tenant's, read by every member of every tenant
  class?: DataClass
  guides?: Record<string, string[]> // the applications each guide is about, by its path without .md (forge 170j-12)
  files: DeployFile[]
  add?: boolean // only add these files, removing none
  dryRun?: boolean
}

export interface DeployResponse extends ResponseStatus {
  volumeId: string
  version: string
  written: string[]
  removed: string[]
  unchanged: string[]
}

export interface FileEntry {
  name: string // without the extension
  type: string // content type, one of fileTypes when created here
  size: number
  modifiedAt?: string
  reading?: FileReading // of a PDF or Word file
}

// How reading a PDF or Word file stands (forge 84b-3), mirroring
// volumeservice.KeptState
export interface FileReading {
  state: 'waiting' | 'reading' | 'ready' | 'partly' | 'scan' | 'empty' | 'locked' | 'failed'
  message?: string // why it could not be read
  pages?: number
  unread?: string // the pages no text was read on: "3, 7 to 9"
  scan?: ScanProgress
}

// How an AI model reads a PDF's scanned pages (forge 84c-2)
export interface ScanProgress {
  active: boolean
  of: number // the pages asked for
  done: number
  missed?: string // the pages it gave up: "3, 7 to 9"
  message?: string // why it stopped by itself, or gave up the last of them
}

// What reading them may cost whoever asks
export interface QuoteScanResponse extends ResponseStatus {
  pages: number
  rest?: number // pages past the most that are read at once
  model?: string
  most?: string // as they pay: "$0.42", "42 credits"
  refused?: string // why it cannot be done
  short?: boolean // the credits left may not be enough for all
}

// A Volume's rule to have scans read as they arrive
export interface ScanRule {
  pages: number // at most, in a month
  read: number // this month
}

// The kinds of file a Volume holds, mirroring volumeservice.FileTypes.
// `editable` ones are made and edited here: a document (forge 35a-1,
// ProseMirror JSON) opens in the rich-text editor (35b-1). The others are
// added as they are (forge 84b-2).
export const fileTypes = [
  { type: 'markdown', label: 'Markdown', extension: '.md', editable: true },
  { type: 'document', label: 'Document', extension: '.doc.json', editable: true },
  { type: 'sheet', label: 'Spreadsheet', extension: '.sheet.json', editable: true }, // forge 80a-1
  { type: 'pdf', label: 'PDF', extension: '.pdf', editable: false },
  { type: 'word', label: 'Word', extension: '.docx', editable: false },
] as const

export interface ListFolderRequest {
  path: VolumePath
}

export interface ListFolderResponse extends ResponseStatus {
  isVolume: boolean
  readOnly?: boolean // in a mirrored or managed Volume, which nobody changes here
  writes: boolean // whether this person may add to it and change what it holds
  class: DataClass // the data class of the Volume holding the folder
  closed?: boolean // whether that Volume is closed to AI
  scans?: ScanRule
  folders: FolderEntry[]
  files: FileEntry[]
}

export interface MakeFolderRequest {
  path: VolumePath
}

export interface MakeFolderResponse extends ResponseStatus {
}

export interface RemoveFolderRequest {
  path: VolumePath
}

export interface RemoveFolderResponse extends ResponseStatus {
}

export interface CreateVolumeRequest {
  path: VolumePath
}

export interface CreateVolumeResponse extends ResponseStatus {
  volumeId?: string
}

export interface CreateFileRequest {
  path: VolumePath // folders down to the file's name, without its extension
  type: string
  content?: string // the new file's text; omitted makes it empty
}

export interface CreateFileResponse extends ResponseStatus {
}

// What happens to a file whose name is taken: ask ('', a 409 file_exists),
// replace the one there, or keep both, this one as "Name 2"
export type Taken = '' | 'replace' | 'keepBoth'

export interface AddFileRequest {
  path: VolumePath // the folder
  name: string // with its extension
  upload: string // the id its pieces were sent under
  size: number
  taken?: Taken
}

export interface AddFileResponse extends ResponseStatus {
  file?: FileEntry // under the name it was given
}

export interface RenameFileRequest {
  path: VolumePath // the file, without its extension
  type: string
  name: string
}

export interface DeleteFileRequest {
  path: VolumePath // the file, without its extension
  type: string
}

export interface FileSpaceResponse extends ResponseStatus {
  files: number
  bytes: number
  maxFile: number // the largest file taken, in bytes
}

// A PDF by its pages (forge 84c-1), mirroring volumedto/Pages.go. Pages are
// counted from 1, and a place on one is left, top, right and bottom in
// ten-thousandths of it, as it is shown.
export type Box = [number, number, number, number]

export interface Mark {
  page: number
  box: Box
}

export interface PagesOutline {
  title: string
  level: number // 1 the highest
  page: number
}

export interface OpenPagesResponse extends ResponseStatus {
  version: string // changes with the file
  title?: string // the document's own, often missing
  sizes: [number, number][] // each page's width and height in points
  outline: PagesOutline[]
  unread: number[] | null // the pages no text could be read on
  scans: number[] | null // those an AI model read from their picture
}

export interface PageLine {
  text: string
  words: [number, ...Box][] // where each begins in text, in characters, then its place
}

export interface ReadPageResponse extends ResponseStatus {
  version: string
  lines: PageLine[]
}

export interface FindInPagesResponse extends ResponseStatus {
  version: string
  found: Mark[][] // each place's marks, one a line
  more: boolean // there are more places than were looked for
}

export interface MarkPassageRequest {
  startLine: number // the passage's lines in the file's text, as a citation has them
  endLine: number
  starts: string // how it begins, by which it is known again
  claim: string // what it was cited for, '' when that is not known
}

export interface MarkPassageResponse extends ResponseStatus {
  version: string
  page: number // to open at, 0 when the passage is gone
  passage: Mark[]
  sentence: Mark[] // the sentence that says what was claimed; empty when unsure
  blocks: number[] | null // of a Word file, the top-level blocks of its document the passage is in; none when it is gone
  says?: string // and that sentence's words
}

// A Word file as a document to read (forge 84c-3)
export interface ReadDocumentResponse extends ResponseStatus {
  version: string // changes with the file
  title?: string
  doc: Record<string, unknown> // ProseMirror JSON
  tracked?: boolean // it holds changes somebody suggested, which are left out
}

// Whether a file is one somebody added as it is, rather than one edited here
export const isAdded = (type: string): boolean => fileTypes.some((t) => t.type === type && !t.editable)
const extensionOf = (type: string) => fileTypes.find((t) => t.type === type)?.extension ?? ''

export const Volume = {
  async listFolder(request: ListFolderRequest): Promise<ListFolderResponse> {
    const response = await http.post<ListFolderResponse>('/kb/volumes/folders/list', request)
    return response.data
  },

  async makeFolder(request: MakeFolderRequest): Promise<MakeFolderResponse> {
    const response = await http.post<MakeFolderResponse>('/kb/volumes/folders/make', request)
    return response.data
  },

  async removeFolder(request: RemoveFolderRequest): Promise<RemoveFolderResponse> {
    const response = await http.post<RemoveFolderResponse>('/kb/volumes/folders/remove', request)
    return response.data
  },

  async createVolume(request: CreateVolumeRequest): Promise<CreateVolumeResponse> {
    const response = await http.post<CreateVolumeResponse>('/kb/volumes/create', request)
    return response.data
  },

  async createFile(request: CreateFileRequest): Promise<CreateFileResponse> {
    const response = await http.post<CreateFileResponse>('/kb/volumes/files/create', request)
    return response.data
  },

  async setClass(request: SetClassRequest): Promise<SetClassResponse> {
    const response = await http.post<SetClassResponse>('/kb/volumes/class', request)
    return response.data
  },

  async deploy(request: DeployRequest): Promise<DeployResponse> {
    const response = await http.post<DeployResponse>('/kb/volumes/deploy', request, { capture: false })
    return response.data
  },

  // Sends a PDF or Word file's pieces on their way to a folder, under upload
  // (newUpload); addFile then puts it there. onProgress is from 0 to 1.
  async sendFile(folder: readonly string[], file: File, upload: string, options: { onProgress?: (done: number) => void; signal?: AbortSignal } = {}): Promise<void> {
    await sendPieces((i) => `/kb/files/pieces/${upload}/${i}?folder=${encodeURIComponent(folder.join('/'))}`, file, options)
  },

  async addFile(request: AddFileRequest): Promise<AddFileResponse> {
    const response = await http.post<AddFileResponse>('/kb/files/add', request)
    return response.data
  },

  async renameFile(request: RenameFileRequest): Promise<AddFileResponse> {
    const response = await http.post<AddFileResponse>('/kb/files/rename', request)
    return response.data
  },

  async deleteFile(request: DeleteFileRequest): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/kb/files/delete', request)
    return response.data
  },

  // Reads a PDF or Word file's text again (forge 84b-3)
  async readAgain(request: DeleteFileRequest): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/kb/files/read', request)
    return response.data
  },

  async quoteScan(path: readonly string[]): Promise<QuoteScanResponse> {
    const response = await http.post<QuoteScanResponse>('/kb/files/scan/quote', { path: { folders: path } })
    return response.data
  },

  async startScan(path: readonly string[]): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/kb/files/scan/start', { path: { folders: path } })
    return response.data
  },

  async stopScan(path: readonly string[]): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/kb/files/scan/stop', { path: { folders: path } })
    return response.data
  },

  // Has a Volume's scans read as they arrive, or no longer without pages
  async setScanRule(path: readonly string[], pages?: number): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/kb/volumes/scans', { path: { folders: path }, on: pages !== undefined, pages })
    return response.data
  },

  async fileSpace(): Promise<FileSpaceResponse> {
    const response = await http.get<FileSpaceResponse>('/kb/files/space')
    return response.data
  },

  // What shows a PDF or Word file: its pages, or its document
  pages(path: readonly string[], type: string): FilePages {
    return filePages('/kb/files', path.join('/') + extensionOf(type))
  },

  // A PDF or Word file itself. Not captured: it is content, and large.
  async fileBytes(path: readonly string[], type: string): Promise<Blob> {
    const response = await http.get<Blob>(`/kb/files/content?path=${encodeURIComponent(path.join('/') + extensionOf(type))}`, { responseType: 'blob', capture: false })
    return response.data
  },

  // Where a PDF or Word file is downloaded
  fileUrl(path: readonly string[], type: string): string {
    return `${API_BASE}/kb/files/content?path=${encodeURIComponent(path.join('/') + extensionOf(type))}`
  },
}
