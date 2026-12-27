// The row to go to once the chosen ones have left a list (forge 7s-3): the
// first below the last of them, else the nearest above, else none.
export function after(ids: string[], chosen: Set<string>): string {
  let last = -1
  ids.forEach((id, i) => {
    if (chosen.has(id)) last = i
  })
  if (last < 0) return ''
  return ids.slice(last + 1).find((id) => !chosen.has(id)) ?? ids.slice(0, last).reverse().find((id) => !chosen.has(id)) ?? ''
}
