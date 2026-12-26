// The road to Aldermere (forge 375 S34). The reeve's letter (S33) goes to
// the capital, Aldermere (a made-up name), days on foot from Hawk's Rest with
// several towns on the way. Travelling into an area named Aldermere with the
// letter plays the journey a day at a time (placeholder towns and lines),
// moves the clock on and reaches step `aldermere`.

export const CAPITAL = 'Aldermere'

export function isAldermere(name: string): boolean {
  return /aldermere/i.test(name)
}
