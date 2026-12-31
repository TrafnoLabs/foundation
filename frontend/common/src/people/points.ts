// Extension points of a person's card (forge 26l-3b)

import type { ComponentType } from 'react'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import { defineExtensionPoint, type Contribution } from '../workbench/extensions/index.ts'

// What a card action and its when() see: whose card it is, who looks at it
// and the installed apps' ids
export interface CardContext extends Record<string, unknown> {
  user: string
  name: string
  me: string
  apps: string[]
  // The tenant of the page the card is on when it is not the viewer's own
  // (forge 099-069): the person may be in that one alone, so an action
  // that reaches them must work there or not be offered
  tenant?: string
}

// An action on a person's card, such as Messaging's Message or Calendar's
// Find a time; shown on other people's cards only
export interface CardActionContribution extends Contribution {
  title: string
  icon?: ComponentType<{ fontSize?: 'small' | 'inherit' }>
  run(ctx: CardContext & { registry?: EditorRegistry }): void | Promise<void>
}

export const cardActions = defineExtensionPoint<CardActionContribution>(
  'people.cardAction',
  "Actions on a person's card (Message, Find a time), given whose card it is",
)

// A part of a person's card an app adds under what People knows of them,
// such as Staff's Reports to and Direct reports (forge 65a-1). It draws
// nothing when it has nothing to say; shown on one's own card too, and not
// in a page of another tenant
export interface CardSectionContribution extends Contribution {
  component: ComponentType<{ ctx: CardContext; registry?: EditorRegistry; onDone?: () => void }>
}

export const cardSections = defineExtensionPoint<CardSectionContribution>(
  'people.cardSection',
  "Parts of a person's card an app adds (who they report to), given whose card it is",
)
