// Client for the backend Collab REST handlers (backend/features/kb/rest/collabhandlers);
// the rooms themselves are channels on the live connection (collab/CollabProvider.ts)

import { http, type ResponseStatus } from './http/client.ts'
import { live } from '../live/LiveConnection.ts'
import type { VolumePath } from './KnowledgeBase.ts'

export { ServiceError } from './http/client.ts'

// Wire DTOs mirroring backend/features/kb/rest/collabdto. uint64 IDs are
// strings, since a JavaScript number cannot hold every uint64.

export interface OpenFileRequest {
  path: VolumePath // folders down to the file's name, without its extension
  type: string
}

export interface OpenFileResponse extends ResponseStatus {
  fileId?: string // the collaboration room, shared by everyone editing the file
  readOnly?: boolean // you may read the Volume but not write it: the room drops your edits
  suggestOnly?: boolean // with readOnly: you may suggest (a page's Commenter, forge 35b-3), so the editor stays in suggesting mode
}

export interface RenameFileResponse extends ResponseStatus {
  name?: string // as it was given, without its extension
}

// A document of a kind other than a volume file (forge 07l): for kind
// record, ref is {entity, id, field}, a markdown field
export interface OpenDocRequest {
  kind: string
  ref: Record<string, unknown>
  // The global tenant, for a document of one of its spaces (forge 68f-2)
  tenant?: string
}

let guest = false

export const Collab = {
  // The guest client says so once, at start (forge 83d-1): its session
  // reaches none of the members' routes, so documents are opened over its
  // live connection
  configure(options: { guest: boolean }) {
    guest = options.guest
  },
  async openFile(request: OpenFileRequest): Promise<OpenFileResponse> {
    const response = await http.post<OpenFileResponse>('/kb/collab/files/open', request)
    return response.data
  },
  // Renames and deletes a file made here (forge 89n), open or not; an added
  // PDF or Word file is Volume's
  async renameFile(request: OpenFileRequest & { name: string }): Promise<RenameFileResponse> {
    const response = await http.post<RenameFileResponse>('/kb/collab/files/rename', request)
    return response.data
  },
  async deleteFile(request: OpenFileRequest): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/kb/collab/files/delete', request)
    return response.data
  },
  // Its room, joined as a file's is; every tenant may open one
  async openDoc(request: OpenDocRequest): Promise<OpenFileResponse> {
    if (guest) {
      const { tenant, ...args } = request
      let opened: OpenFileResponse = {}
      await live.call('collab.openDoc', args, (event, data) => {
        if (event === 'opened') opened = data as OpenFileResponse
      }, undefined, tenant)
      return opened
    }
    const response = await http.post<OpenFileResponse>('/collab/docs/open', request)
    return response.data
  },
}
