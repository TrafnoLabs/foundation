// What this tab draws besides the setting: the last theme remembered before
// the setting has been read, and a theme being tried on, which goes back by
// itself (forge 82g-2) so one nobody can read traps no one.

import { useSyncExternalStore } from 'react'
import type { AppTheme } from './points.ts'
import { readRemembered } from './remembered.ts'
import { defaultChoice, type ThemeChoice } from './resolve.ts'

export interface Trial {
  theme: AppTheme
  ends: number // ms since the epoch
}

export const trialSeconds = 30

interface State {
  choice: ThemeChoice
  trial?: Trial
}

const listeners = new Set<() => void>()
let state: State = { choice: readRemembered()?.choice ?? defaultChoice }
let timer: ReturnType<typeof setTimeout> | undefined

function set(next: State) {
  state = next
  for (const l of listeners) l()
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

export const themeStore = {
  // The setting as the server gives it
  chosen(choice: ThemeChoice) {
    const now = state.choice
    if (choice.app !== now.app || choice.layout !== now.layout || choice.flow !== now.flow) set({ ...state, choice })
  },
  tryOn(theme: AppTheme) {
    clearTimeout(timer)
    timer = setTimeout(() => themeStore.endTrial(), trialSeconds * 1000)
    set({ ...state, trial: { theme, ends: Date.now() + trialSeconds * 1000 } })
  },
  // The trial becomes the choice, already saved, with nothing drawn between
  kept(app: string) {
    clearTimeout(timer)
    set({ choice: { ...state.choice, app } })
  },
  endTrial() {
    clearTimeout(timer)
    if (state.trial) set({ choice: state.choice })
  },
}

export const useThemeState = (): State => useSyncExternalStore(subscribe, () => state)
