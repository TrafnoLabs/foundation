import { live } from '../live/LiveConnection.ts'

// Copying one thing into another tenant of the person's (forge 79c-3).
export type CopyKind = 'page' | 'task' | 'idea' | 'event' | 'file'

export interface CopyPlace {
  id: string
  name: string
  closed?: boolean // nothing there is read by an AI model
}

export interface CopyTarget {
  id: string
  name: string
  personal?: boolean
  problem?: string // why nothing can be copied there now
  places: CopyPlace[] // empty when there is nothing to choose
}

export interface CopyLook {
  kind: CopyKind
  title: string
  goes: string[]
  stays: string[]
  closed?: boolean // the original is closed to AI
  where?: string // what a place is called: Volume, Project…
  tenants: CopyTarget[]
}

export interface Copied {
  tenant: string
  link: string // opens the copy there
  left?: string[] // what could not be copied after all
}

export interface CopyRule {
  forbidden: boolean
  owner: boolean // the caller is, and may change it
}

async function ask<T>(name: string, args: Record<string, unknown>): Promise<T> {
  let out: T | undefined
  await live.call(name, args, (_, data) => { out = data as T })
  if (!out) throw new Error('The server gave no answer')
  return out
}

export const CopyTo = {
  look: (kind: CopyKind, id: string) => ask<CopyLook>('copyTo.look', { kind, id }),
  copy: (kind: CopyKind, id: string, to: string, place: string) => ask<Copied>('copyTo.copy', { kind, id, to, place }),
  // Whether a business forbids copying out of it; forbid sets that
  rule: (tenant: string, forbid?: boolean) => ask<CopyRule>('copyTo.rule', { tenant, ...(forbid === undefined ? {} : { forbid }) }),
}
