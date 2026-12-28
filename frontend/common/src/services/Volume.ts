// Client for the backend Volume REST handlers (backend/features/kb/rest/volumehandlers)

import { http, type ResponseStatus } from './http/client.ts'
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
}

// The file types createFile accepts, mirroring volumeservice.FileTypes.
// `editable` is whether the workbench has an editor for it: a document
// (forge 35a-1, ProseMirror JSON) opens in the rich-text editor (35b-1).
export const fileTypes = [
  { type: 'markdown', label: 'Markdown', extension: '.md', editable: true },
  { type: 'document', label: 'Document', extension: '.doc.json', editable: true },
  { type: 'sheet', label: 'Spreadsheet', extension: '.sheet.json', editable: true }, // forge 80a-1
] as const

export interface ListFolderRequest {
  path: VolumePath
}

export interface ListFolderResponse extends ResponseStatus {
  isVolume: boolean
  readOnly?: boolean // in a mirrored or managed Volume, which nobody changes here
  class: DataClass // the data class of the Volume holding the folder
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
}
