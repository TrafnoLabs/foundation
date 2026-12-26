// Making a theme (forge 82g-2): a whole one from one colour, and the nearest
// shades that can be read. Pure, tested by make.test.ts.

import { contrastRatio, fromHsl, mix, readable, textOn, toHsl } from './color.ts'
import { checkTokens, tokenPairs, type Failure } from './contrast.ts'
import { complete } from './derive.ts'
import type { ColorToken, Mode, ThemeTokens } from './tokens.ts'

const signals: Record<Mode, Pick<ThemeTokens, 'success' | 'warning' | 'danger'>> = {
  light: { success: '#2e7d32', warning: '#a85b00', danger: '#c62828' },
  dark: { success: '#81c784', warning: '#ffb74d', danger: '#ef8a80' },
}

// A theme around one colour. The colour itself is kept where it can be: as
// the accent when words in it can be read, else as the buttons', with the
// accent a shade of it.
export function themeFromColor(color: string, mode: Mode, keep: Pick<ThemeTokens, 'radius' | 'density' | 'bodyFont' | 'headingFont'> = { radius: 8, density: 'comfortable', bodyFont: 'standard', headingFont: 'standard' }): ThemeTokens {
  const [h, s] = toHsl(color)
  const tint = (most: number, l: number) => fromHsl(h, Math.min(s, most), l)
  const paper = mode === 'light' ? { background: tint(0.4, 0.97), surface: '#ffffff', text: tint(0.35, 0.13), quiet: tint(0.18, 0.35) } : { background: tint(0.3, 0.07), surface: tint(0.25, 0.115), text: tint(0.25, 0.92), quiet: tint(0.14, 0.7) }
  const bar = mix(paper.background, paper.text, 0.05)
  const accent = readable(color, [paper.background, paper.surface, bar], 4.5) ?? paper.text
  const pale = accent !== color
  return makeReadable({
    mode,
    ...paper,
    accent,
    accentText: textOn(accent),
    line: mix(paper.background, paper.text, 0.15),
    ...signals[mode],
    ...(pale && contrastRatio(color, paper.surface) > 1.25 && { button: color, buttonText: textOn(color) }),
    radius: keep.radius,
    density: keep.density,
    bodyFont: keep.bodyFont,
    headingFont: keep.headingFont,
  })
}

const failsFor = (tokens: ThemeTokens, token: ColorToken) => checkTokens(tokens).filter((f) => f.token === token)

// What changing one token to the nearest shade that passes gives; undefined
// when no shade of it can (its surfaces are too far apart).
export function fixOf(tokens: ThemeTokens, token: ColorToken): Partial<ThemeTokens> | undefined {
  if (!failsFor(tokens, token).length) return undefined
  const t = complete(tokens)
  // Text on a button is the accent's unless the button has a colour of its own
  if (token === 'buttonText' && !tokens.button && !tokens.buttonText) return fixOf(tokens, 'accentText')
  const pairs = tokenPairs.filter((p) => p.token === token)
  const c = readable(t[token], pairs.map((p) => t[p.on]), Math.max(...pairs.map((p) => p.needs)))
  return c ? { [token]: c } : undefined
}

// Every failing colour moved to the nearest shade that passes. Pages whose
// surfaces no colour can be read on alike lose the odd one out.
export function makeReadable(tokens: ThemeTokens): ThemeTokens {
  let t = { ...tokens }
  for (let i = 0; i < 40; i++) {
    const found: Failure | undefined = checkTokens(t)[0]
    if (!found) return t
    if (!found.token) {
      const chart = t.chart!.map((c) => readable(c, [t.surface], 3) ?? t.text)
      t = { ...t, chart }
      continue
    }
    const fix = fixOf(t, found.token)
    if (fix) {
      t = { ...t, ...fix }
      continue
    }
    // First the bar worked out from the page, then the page's own, then one
    // surface everywhere, on which black or white always can be read
    if (t.bar === t.background) t = { ...t, surface: t.background }
    else if (t.bar) {
      const { bar: _, ...rest } = t
      t = rest
    } else t = { ...t, bar: t.background }
  }
  return t
}

// The main colours of a picture's pixels (RGBA), most of it first: counted in
// coarse boxes, each given by its average, near ones taken once.
export function mainColors(pixels: Uint8ClampedArray, most = 8): string[] {
  const boxes = new Map<number, [number, number, number, number]>()
  for (let i = 0; i + 3 < pixels.length; i += 4) {
    if (pixels[i + 3] < 128) continue
    const [r, g, b] = [pixels[i], pixels[i + 1], pixels[i + 2]]
    const key = ((r >> 4) << 8) | ((g >> 4) << 4) | (b >> 4)
    const box = boxes.get(key)
    if (box) {
      box[0] += r
      box[1] += g
      box[2] += b
      box[3]++
    } else boxes.set(key, [r, g, b, 1])
  }
  const all = [...boxes.values()].sort((a, b) => b[3] - a[3]).map(([r, g, b, n]) => [r / n, g / n, b / n])
  const out: number[][] = []
  for (const c of all) {
    if (out.length >= most) break
    if (out.every((o) => Math.hypot(o[0] - c[0], o[1] - c[1], o[2] - c[2]) > 36)) out.push(c)
  }
  return out.map((c) => '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join(''))
}
