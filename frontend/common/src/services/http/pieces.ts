// A file sent in pieces of 8 MB, each its own request tried again a few
// times, so a connection that drops costs one piece (forge 74c-1, shared
// since forge 84b-2 by records' files and Volumes').

import { http } from './client.ts'

// PIECE is the backend's data.PieceSize and volumeservice.PieceSize.
export const PIECE = 8 << 20
const TRIES = 5

export function newUpload(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, '0')).join('')
}

// sendPieces sends each piece to url(its place, from 0). onProgress is from
// 0 to 1, leaving the last step for putting them together.
export async function sendPieces(url: (index: number) => string, file: File, { onProgress, signal }: { onProgress?: (done: number) => void; signal?: AbortSignal } = {}): Promise<void> {
  const count = Math.ceil(file.size / PIECE)
  for (let i = 0; i < count; i++) {
    for (let tried = 1; ; tried++) {
      signal?.throwIfAborted()
      try {
        await http.post(url(i), file.slice(i * PIECE, (i + 1) * PIECE), {
          headers: { 'Content-Type': 'application/octet-stream' }, capture: false, signal,
          onUploadProgress: (e) => onProgress?.((i + Math.min(1, e.loaded / PIECE)) / (count + 1)),
        })
        break
      } catch (err) {
        signal?.throwIfAborted()
        const status = (err as { status?: number }).status ?? 0
        if (tried === TRIES || (status >= 400 && status < 500)) throw err
        await new Promise((r) => setTimeout(r, 1000 * 2 ** (tried - 1)))
      }
    }
    onProgress?.((i + 1) / (count + 1))
  }
}
