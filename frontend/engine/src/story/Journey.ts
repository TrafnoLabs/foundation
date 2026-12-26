// The road to Aldermere (forge 375 S34). The reeve's letter (S33) goes to
// the capital, Aldermere (a made-up name), days on foot from Hawk's Rest with
// several towns on the way. Travelling into an area named Aldermere with the
// letter plays the journey a day at a time (placeholder towns and lines),
// moves the clock on JOURNEY_DAYS days and reaches step `aldermere`.

export const CAPITAL = 'Aldermere'
export const JOURNEY_DAYS = 4

export function isAldermere(name: string): boolean {
  return /aldermere/i.test(name)
}

// The clock after the journey: JOURNEY_DAYS on, arriving at noon
export function afterJourney(clock: { day: number; hour: number }): { day: number; hour: number } {
  return { day: clock.day + JOURNEY_DAYS, hour: 12 }
}
