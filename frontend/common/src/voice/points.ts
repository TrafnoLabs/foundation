// Extension point of the browser's end of phone calls (forge 63c-3): how a
// browser window joins a call at a carrier, by the carrier's connector type.

import { defineExtensionPoint, type Contribution } from '../workbench/extensions/index.ts'

export type CallState = '' | 'starting' | 'ringing' | 'answered' | 'ended'

// What a window joins with
export interface Joining {
  client: string // the name the call rings
  token: string // the carrier's, for this window alone
  microphone: MediaStream // the person's voice, already allowed; whoever joins need not stop it
  speaker?: string // the id of the speaker the person chose; left out is the computer's own
  lost(reason: string): void // the sound is gone, and will not come back by itself
}

// A window that has joined: it picks up by itself when the carrier rings it
export interface Joined {
  mute(on: boolean): void
  heard?(state: CallState): void // where the call stands now
  microphone?(stream: MediaStream): Promise<void> // another one is used from now on; the old one is stopped after
  speaker?(id: string | undefined): void // the other person is heard there from now on
  leave(): void
}

// The browser half of a carrier: its id is the connector type, such as
// "voicetest.phone". Import the carrier's own library inside join, so that
// only a window with a call loads it.
export interface PhoneContribution extends Contribution {
  join(how: Joining): Promise<Joined>
}

export const phones = defineExtensionPoint<PhoneContribution>('voice.phone', "How a browser window joins a phone call, by the carrier's connector type")
