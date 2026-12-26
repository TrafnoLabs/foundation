// The hearth-watch meets at Hawk's Rest (forge 375 S31): R by its hearth
// calls it together, and later tells the reeve of the second village (S33).
// What they say is the story's (scenes council and reeve).

export function isHawksRest(name: string): boolean {
  return /hawk'?s rest/i.test(name)
}
