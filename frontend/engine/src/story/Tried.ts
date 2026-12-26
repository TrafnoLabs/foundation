// The night the ward is tried (forge 375 S23; the design's hearth raids:
// "the threat comes through the home", and its wards: "so nothing unwelcome
// crosses"). After the ward is laid (S22), R by Hawk's Rest's hearth waits
// for the next night with no moon. Past midnight something tries the door
// and stops at the ward; then the hearthstone moves, and one comes up
// through the hearth instead. Held until dawn, it leaves the hearth lore:
// a hearthstone is a threshold too, for the hearth wards still to come.

import type { NightOptions } from '../defence/HearthNight.ts'

// The night at Hawk's Rest: one comes through, alone, and dawn comes sooner
// than at the farmhouse (nobody keeps the watch but the character)
export const TRIED_NIGHT: Required<Pick<NightOptions, 'raiders' | 'length'>> = { raiders: 1, length: 70 }
