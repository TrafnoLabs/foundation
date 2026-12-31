// Files for a form filled in inside the app (forge 60e-4): each is checked
// against its question and kept for that form alone, then named in the
// answers form.submit takes.

import type { FileRef } from './Records.ts'
import { http, type ResponseStatus } from './http/client.ts'

interface UploadResponse extends ResponseStatus {
  file?: FileRef
}

export const Forms = {
  async upload(form: string, field: string, file: File): Promise<UploadResponse> {
    const body = new FormData()
    body.append('form', form)
    body.append('field', field)
    body.append('file', file)
    return (await http.post<UploadResponse>('/forms/files', body, { headers: { 'Content-Type': 'multipart/form-data' }, capture: false })).data
  },
}
