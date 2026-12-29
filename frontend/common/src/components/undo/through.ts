// What a person's change came through: a program they connected (forge
// 077e-2), or the actor as it is named
export function through(actor: string): string {
  if (actor === 'claude') return ', through Claude'
  return actor === 'claude-code' ? ', through Claude Code' : ` (${actor})`
}
