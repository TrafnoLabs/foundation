// Knowledge Base Volumes: the root directories of the knowledge base
export class VolumesObject {
  readonly kind = 'volumes'
  readonly id: string
  readonly name = 'Libraries'

  constructor(id: string) {
    this.id = id
  }
}
