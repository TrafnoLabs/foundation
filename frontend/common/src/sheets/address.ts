// Cells as people name them: A1, $B$7, AA10. Columns count from 0 here.

export function columnName(index: number): string {
  let name = ''
  for (let n = index + 1; n > 0; n = Math.floor((n - 1) / 26)) name = String.fromCharCode(65 + ((n - 1) % 26)) + name
  return name
}

// The column a name such as AB names, or -1
export function columnIndex(name: string): number {
  if (!/^[A-Za-z]{1,3}$/.test(name)) return -1
  let n = 0
  for (const c of name.toUpperCase()) n = n * 26 + c.charCodeAt(0) - 64
  return n - 1
}

export function cellName(col: number, row: number): string {
  return columnName(col) + (row + 1)
}

// How a sheet's name is written before the ! of a formula
export function sheetPrefix(name: string): string {
  const plain = /^[\p{L}_][\p{L}\p{N}_]*$/u.test(name) && !/^([A-Za-z]{1,3}\d+|r\d*c?\d*|c\d*|true|false)$/i.test(name)
  return (plain ? name : `'${name.replaceAll("'", "''")}'`) + '!'
}
