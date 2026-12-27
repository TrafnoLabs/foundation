// Colour arithmetic for themes (forge 82): contrast as WCAG 2 measures it,
// mixing, and the nearest shade that is easy to read. Pure; features/ui/themes
// in Go does the same sums, and both are held to testdata/contrast.json there.

export type Rgb = [number, number, number]

const hex6 = /^#[0-9a-f]{6}$/i

export const isHex = (s: unknown): s is string => typeof s === 'string' && hex6.test(s)

export function rgb(hex: string): Rgb {
  if (!isHex(hex)) throw new Error(`not a colour: ${hex}`)
  return [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)) as Rgb
}

const two = (n: number) => Math.round(Math.max(0, Math.min(255, n))).toString(16).padStart(2, '0')
export const toHex = ([r, g, b]: Rgb): string => `#${two(r)}${two(g)}${two(b)}`

// b over a: share of b, from 0 to 1
export function mix(a: string, b: string, share: number): string {
  const x = rgb(a)
  const y = rgb(b)
  return toHex(x.map((v, i) => v + (y[i] - v) * share) as Rgb)
}

export function alphaOf(hex: string, share: number): string {
  return `rgba(${rgb(hex).join(', ')}, ${share})`
}

export function luminance(hex: string): number {
  const [r, g, b] = rgb(hex).map((v) => {
    const s = v / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

// 1 (the same) to 21 (black on white)
export function contrastRatio(a: string, b: string): number {
  const x = luminance(a)
  const y = luminance(b)
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

// The colour nearest to this one that reaches ratio on every one of
// surfaces: itself when it does, else moved toward black or white,
// whichever is reached first. undefined when neither can.
export function readable(color: string, surfaces: string[], ratio: number): string | undefined {
  const passes = (c: string) => surfaces.every((s) => contrastRatio(c, s) >= ratio)
  if (passes(color)) return color
  for (let i = 1; i <= 100; i++) {
    for (const end of ['#000000', '#ffffff']) {
      const c = mix(color, end, i / 100)
      if (passes(c)) return c
    }
  }
  return undefined
}

// Black or white-ish text for a filled colour, which may be one somebody
// else's browser gave
export const textOn = (fill: string): string => (!isHex(fill) || contrastRatio('#ffffff', fill) >= 4.5 ? '#ffffff' : contrastRatio('#000000', fill) > contrastRatio('#ffffff', fill) ? '#111111' : '#ffffff')

export function toHsl(hex: string): [number, number, number] {
  const [r, g, b] = rgb(hex).map((v) => v / 255)
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const l = (max + min) / 2
  const d = max - min
  if (d === 0) return [0, 0, l]
  const s = d / (1 - Math.abs(2 * l - 1))
  const h = max === r ? ((g - b) / d + 6) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4
  return [h * 60, s, l]
}

export function fromHsl(h: number, s: number, l: number): string {
  const a = s * Math.min(l, 1 - l)
  const f = (n: number) => {
    const k = (n + (((h % 360) + 360) % 360) / 30) % 12
    return 255 * (l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1)))
  }
  return toHex([f(0), f(8), f(4)])
}
