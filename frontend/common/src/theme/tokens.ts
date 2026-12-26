// What a theme is (forge 82): a handful of colours by what they are for, a
// corner size, a density and two fonts. Data only: nothing in a theme is CSS
// or runs, so one can be shared without looking inside it first.

export type Mode = 'light' | 'dark'
export type Density = 'comfortable' | 'compact'

export interface ThemeTokens {
  mode: Mode
  background: string // the page
  surface: string // cards, dialogs, nodes, the open tab
  text: string
  quiet: string // text that matters less
  accent: string // links, what is selected, focus
  accentText: string // on a filled accent
  line: string // borders and dividers
  success: string
  warning: string
  danger: string
  second?: string // a second accent; the accent, quieter, when left out
  bar?: string // the menu and the strips of tabs; near the surface when left out
  button?: string // a filled button, when it is not the accent
  buttonText?: string
  chart?: string[] // up to six; the checked palette of its mode when left out
  radius: number // px
  density: Density
  bodyFont: string // a font's id (fonts.ts)
  headingFont: string
}

// The tokens that are colours, in the order an editor lists them
export const colorTokens = ['background', 'surface', 'bar', 'text', 'quiet', 'accent', 'accentText', 'second', 'button', 'buttonText', 'line', 'success', 'warning', 'danger'] as const
export type ColorToken = (typeof colorTokens)[number]
export const optionalColors: ReadonlySet<ColorToken> = new Set(['bar', 'second', 'button', 'buttonText'])

export const tokenLabels: Record<ColorToken, string> = {
  background: 'Background',
  surface: 'Surface',
  bar: 'Menu and tab bar',
  text: 'Text',
  quiet: 'Quiet text',
  accent: 'Accent',
  accentText: 'Text on the accent',
  second: 'Second accent',
  button: 'Button',
  buttonText: 'Text on a button',
  line: 'Lines',
  success: 'Success',
  warning: 'Warning',
  danger: 'Danger',
}

export const maxCharts = 6
export const maxRadius = 24
