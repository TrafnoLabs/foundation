// Entity type fields as entity.describe gives them, and the helpers the
// record.* renderers share (backend/features/records: Records.go,
// FieldTypes.go, Values.go)

export interface FieldOption {
  id: string
  name: string
  color?: string
}

export interface Field {
  id: string
  name: string
  type: string
  description?: string
  required?: boolean
  hidden?: boolean
  options?: FieldOption[]
  // where narrows the choices, such as to one project's statuses: a page
  // adds it to the field it shows; no entity type holds it (forge 30p-5)
  relation?: { entity: string; many?: boolean; inverse?: string; where?: Record<string, unknown> }
  scale?: number
  currency?: string
  format?: string // text: "url", shown as a link and edited beside a button opening it
  contract?: string // connection: only connections of types implementing it
  items?: Field
  fields?: Field[]
  returns?: string
}

export type RecordValues = Record<string, unknown>

// Types whose values the record's own events write, never a command
const computed = new Set(['formula', 'rollup', 'autoNumber', 'createdAt', 'updatedAt', 'createdBy'])

export function isComputed(f: Field): boolean {
  return computed.has(f.type)
}

// The field a computed value is shown as: a formula or rollup by what it
// returns, the automatic ones by their kind
export function shownAs(f: Field): Field {
  switch (f.type) {
    case 'formula':
    case 'rollup':
      return f.returns ? { ...f, type: f.returns } : { ...f, type: 'text' }
    case 'autoNumber':
      return { ...f, type: 'number' }
    case 'createdAt':
    case 'updatedAt':
      return { ...f, type: 'dateTime' }
    case 'createdBy':
      return { ...f, type: 'user' }
  }
  return f
}

// Whether two values are the same, as the server compares them (JSON): the
// order of an object's keys says nothing, since the server gives a file back
// with its keys in another order than the upload did (forge 099-098)
export function same(a: unknown, b: unknown): boolean {
  return sorted(a) === sorted(b)
}

function sorted(value: unknown): string {
  return JSON.stringify(value ?? null, (_, v: unknown) =>
    v !== null && typeof v === 'object' && !Array.isArray(v) ? Object.fromEntries(Object.entries(v).sort(([a], [b]) => (a < b ? -1 : 1))) : v)
}

// The fields a form or a detail shows, in their order
export function visibleFields(fields: Field[] | undefined): Field[] {
  return (fields ?? []).filter((f) => !f.hidden)
}
