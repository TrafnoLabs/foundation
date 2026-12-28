// A PDF (forge 84c-1) or Word file (84c-3) in a Volume, opened to read. Its id is its path from
// the knowledge base root with its extension, so that it opens again with
// the workspace and a link can name it.
export class FileObject {
  readonly kind = 'file'
  readonly id: string // legal/Lease.pdf
  readonly path: readonly string[] // the folders, then the file's name without its extension
  readonly type: string
  readonly name: string // tab text
  readonly helpText: string // tab hover: the full path, the root being "/"

  constructor(path: readonly string[], type: string, extension: string) {
    this.id = path.join('/') + extension
    this.path = path
    this.type = type
    this.name = (path.at(-1) ?? '') + extension
    this.helpText = `/${this.id}`
  }
}
