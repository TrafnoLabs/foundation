// The models, pictures and sounds of games (forge 393j-1), kept once by the
// hash of their bytes. One put in belongs to a game once an asset part of
// it names the hash.

import { API_BASE, http, type ResponseStatus } from './http/client.ts'

export interface GameFile {
  type: string // glb, png, jpg, webp, ogg, mp3 or wav
  sha256: string
  size: number
  width?: number // a picture's
  height?: number
  triangles?: number // a model's
}

interface PutResponse extends ResponseStatus {
  file?: GameFile
}

export const GameFiles = {
  url: (sha256: string) => `${API_BASE}/game/files/${sha256}`,
  // Looks at a file and keeps it. One a game cannot use is refused with why;
  // progress is told from 0 to 1.
  async put(file: Blob, progress?: (done: number) => void): Promise<GameFile> {
    const response = await http.post<PutResponse>('/game/files', file, {
      headers: { 'Content-Type': 'application/octet-stream' },
      capture: false,
      onUploadProgress: (e) => progress?.(e.total ? e.loaded / e.total : 0),
    })
    return response.data.file!
  },
  async open(sha256: string): Promise<ArrayBuffer> {
    const response = await http.get<ArrayBuffer>(`/game/files/${sha256}`, { responseType: 'arraybuffer', capture: false })
    return response.data
  },
}
