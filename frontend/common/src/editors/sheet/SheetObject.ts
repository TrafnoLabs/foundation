// A spreadsheet in a Volume (forge 80a-3), opened from the Volume editor
// or a citation and edited by everyone who has it open
export class SheetObject {
  readonly kind = 'sheet'
  readonly id: string
  readonly fileId: string // the collaboration room
  readonly path: readonly string[] // folders from the knowledge base root, then the file's name
  readonly name: string // tab text
  readonly helpText: string // tab hover: the full path, the root being "/"
  readonly readOnly: boolean // the user may read the Volume but not write it

  constructor(fileId: string, path: readonly string[], readOnly = false) {
    this.id = `sheet-${fileId}`
    this.fileId = fileId
    this.path = path
    this.name = path.at(-1) ?? ''
    this.helpText = `/${path.join('/')}${readOnly ? ' (read-only)' : ''}`
    this.readOnly = readOnly
  }
}
