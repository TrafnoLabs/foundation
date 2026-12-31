// The fonts a theme may name. A theme holds an id, never a font family or an
// address, so nothing is fetched from outside; an app adds its bundled ones
// with loadFont (Forge's src/themes/fonts.ts). The ids are the server's too
// (features/ui/themes Fonts): one it does not know is refused there.

import type { ThemeTokens } from './tokens.ts'

export interface ThemeFont {
  id: string
  title: string
  family: string
  spacing?: number // em between its letters when it draws a small heading: a narrow face runs together there
  words?: number // em more between its words: swashes reach into the gap
  ink?: { above: number; below: number; sides: number } // em its letters reach from the middle of a line, and past its ends
  headingsOnly?: true // handwriting: nobody reads a page of it
}

const sans = `system-ui, 'Segoe UI', Roboto, sans-serif`
const serif = `Georgia, 'Times New Roman', serif`

export const themeFonts: readonly ThemeFont[] = [
  { id: 'standard', title: 'Standard', family: `Roboto, Helvetica, Arial, sans-serif` }, // MUI's own
  { id: 'system', title: 'This computer’s', family: sans },
  { id: 'georgia', title: 'Georgia', family: serif },
  { id: 'inter', title: 'Inter', family: `'Inter Variable', ${sans}` },
  { id: 'hanken-grotesk', title: 'Hanken Grotesk', family: `'Hanken Grotesk Variable', ${sans}` },
  { id: 'nunito', title: 'Nunito', family: `'Nunito Variable', ${sans}` },
  { id: 'source-serif', title: 'Source Serif', family: `'Source Serif 4 Variable', ${serif}` },
  { id: 'instrument-serif', title: 'Instrument Serif', family: `'Instrument Serif', ${serif}`, spacing: 0.045 },
  { id: 'great-vibes', title: 'Great Vibes', family: `'Great Vibes', ${serif}`, words: 0.14, ink: { above: 1, below: 0.825, sides: 0.2 }, headingsOnly: true },
]

export const fontFamily = (id: string): string => (themeFonts.find((f) => f.id === id) ?? themeFonts[0]).family

// The letter spacing of a heading in a font; a large one needs less of it
export function headingSpacing(id: string, large = false): string {
  const em = themeFonts.find((f) => f.id === id)?.spacing
  return `${em && !large ? em : 0.01}em`
}

export const headingWords = (id: string): string => `${themeFonts.find((f) => f.id === id)?.words ?? 0}em`

// The padding a heading needs so that a box that scrolls or cuts what does not
// fit, such as one line with an ellipsis, leaves its letters whole (forge
// 099-150). lineHeight is the heading's own, in em.
export function headingRoom(id: string, lineHeight: number): { padding?: string } {
  const ink = themeFonts.find((f) => f.id === id)?.ink
  if (!ink) return {}
  const em = (n: number) => `${Math.max(0, Number(n.toFixed(3)))}em`
  return { padding: `${em(ink.above - lineHeight / 2)} ${em(ink.sides)} ${em(ink.below - lineHeight / 2)}` }
}

const loaders = new Map<string, () => Promise<unknown>>()

export function loadFont(id: string, load: () => Promise<unknown>) {
  loaders.set(id, load)
}

// Resolves once the theme's fonts can be drawn, and those its tweak names
// (AppTheme.fonts) besides its text's and headings'. A font that cannot be
// fetched leaves its fallback, never the theme unapplied.
export async function fontsReady(t: Pick<ThemeTokens, 'bodyFont' | 'headingFont'>, others: readonly string[] = []): Promise<void> {
  const ids = [...new Set([t.bodyFont, t.headingFont, ...others])].filter((id) => loaders.has(id))
  await Promise.all(ids.map(async (id) => {
    try {
      await loaders.get(id)!()
      const first = fontFamily(id).split(',')[0]
      await Promise.all(['400', '600'].map((w) => document.fonts.load(`${w} 16px ${first}`)))
    } catch {
      // its fallback is drawn
    }
  }))
}
