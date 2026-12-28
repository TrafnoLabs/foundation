// Which themes are drawn, from what a person chose and what this app has.
// Pure, tested by resolve.test.ts.

import type { Mode } from './tokens.ts'

export interface ThemeChoice {
  app: string // a theme's id, or 'system'
  layout: string // or 'match'
  flow: string
}

export const systemTheme = 'system'
export const matchTheme = 'match'
export const defaultChoice: ThemeChoice = { app: systemTheme, layout: matchTheme, flow: matchTheme }

interface Named {
  id: string
}

export interface Available<A extends Named, S extends Named> {
  app: readonly A[]
  layout: readonly S[]
  flow: readonly S[]
}

const find = <T extends Named>(all: readonly T[], id: string) => all.find((t) => t.id === id)

// An id nobody here contributes (a theme since deleted, another app's) is the
// default: the system's for the app, the app's for the other two.
export function resolveThemes<A extends Named & { tokens: { mode: Mode } }, S extends Named>(choice: ThemeChoice, have: Available<A, S>, system: Mode): { app: A; layout: S; flow: S } {
  const app = find(have.app, choice.app) ?? find(have.app, system) ?? have.app[0]
  const surface = (all: readonly S[], id: string) => find(all, id) ?? find(all, app.id) ?? find(all, app.tokens.mode) ?? all[0]
  return { app, layout: surface(have.layout, choice.layout), flow: surface(have.flow, choice.flow) }
}

// A workspace's own themes over the person's default (forge 82j): what it
// does not name is left to the default
export const choiceIn = (value: unknown, own: unknown): ThemeChoice => choiceOf(own, choiceOf(value))

// The setting's value as a choice, whatever it holds
export function choiceOf(value: unknown, otherwise = defaultChoice): ThemeChoice {
  const v = (value ?? {}) as Partial<Record<keyof ThemeChoice, unknown>>
  const text = (k: keyof ThemeChoice) => (typeof v[k] === 'string' && v[k] ? (v[k] as string) : otherwise[k])
  return { app: text('app'), layout: text('layout'), flow: text('flow') }
}
