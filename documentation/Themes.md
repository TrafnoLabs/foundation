# Themes

How an app looks is a person's choice (forge iteration 82). Three things are chosen separately, since each draws another kind of surface:

| Choice | Draws | Setting (`ui.theme`) |
|---|---|---|
| App | MUI's pages, editors and dialogs, and what follows them: Monaco, CodeMirror, Milkdown, TipTap, mermaid, charts, sandboxed HTML | `app`, default `system` (Light or Dark, as the computer is) |
| Tabs and borders | flexlayout, in the workbench and in every layout nested in an editor or app | `layout`, default `match` |
| Blueprints and diagrams | React Flow's canvases | `flow`, default `match` |

**Each workspace may have themes of its own** (forge 82j), so a person can tell at a glance which one they are in. From the nearest to the widest, field by field: the workspace's own choice, the person's default, their tenant's, the shipped default. A workspace belongs to one person in one tenant, so its choice does too. It is kept on the workspace (`workspace.theme`, [Workspaces.md](Workspaces.md#changed-in-forge-82j)); the section holds the other two in its scopes `tenant` and `user`, the second the same in every tenant of theirs. The server keeps theme ids without knowing which exist, and the browser draws one it does not know as the default. An older release ignores the section.

## A theme is tokens
`ThemeTokens` (`frontend/common/src/theme/tokens.ts`; `features/ui/themes/tokens.go` in Go) is a mode, colours by what they are for, a corner size, a density and two fonts by id. It holds no CSS and nothing that runs, so a theme somebody sends can be used without looking inside it first.

| Token | For | When left out |
|---|---|---|
| `background`, `surface` | the page; cards, dialogs, nodes and the open tab | – |
| `bar` | the menu and the strips of tabs | near the surface |
| `text`, `quiet` | words, and words that matter less | – |
| `accent`, `accentText` | links, what is selected, focus; words on a filled accent | – |
| `second` | a second accent | the accent, quieter |
| `button`, `buttonText` | a filled button | the accent and its text |
| `line` | borders | – |
| `success`, `warning`, `danger` | their meaning | – |
| `chart` | up to six chart colours | the checked palette of the mode |
| `radius`, `density`, `bodyFont`, `headingFont` | 0 to 24 px; `comfortable` or `compact`; `theme/fonts.ts` | – |

`theme/derive.ts` works out MUI's options, flexlayout's `--flexlayout-*` variables and React Flow's `--xy-*` variables from them.

**Headings** are spaced by their font (forge 099-091): `ThemeFont.spacing`, in em, is what a narrow face such as Instrument Serif needs at the size of a page's or a pane's title (`h5`, `h6`); `h1` to `h4` need less. `headingSpacing` gives it to MUI's headings and, as `--heading-spacing`, to a page's own `h1` and `h2`; what draws headings itself (messages, documents, notes) takes `theme.typography.h6.letterSpacing` with the font. Never give a heading a letter spacing in pixels: it stays when the size changes. A handwriting font (forge 099-111, Great Vibes) also has `words`, room between its words, which its swashes reach into, and `headingsOnly`: the theme editor does not offer it for text and the server refuses it there (`HeadingFonts`). Its letters reach out of their line, so it has `ink` too (forge 099-150): `headingRoom` turns that into padding on `h1` to `h6`, or a box that scrolls or cuts, such as a `mui.box` that grows, cuts the letters. Its `@font-face` draws it larger with `size-adjust` and answers to every weight, since a browser's own bold fills its loops.

**A heading typed all in capitals is drawn in mixed case**, in every theme (forge 099-141): *NEW APPS* shows as *New Apps*. `components/markdown/headingCase.ts` holds the rule: capitals at the start of words, small words small (*What's New in the CRM*), abbreviations as typed (any with no vowel or a digit, and the list `kept`; add one there). A heading with one small letter is left alone. Only the drawing changes, never the text: messages through `MessageText.tsx`, Markdown (notes, chat replies, guides) through `livePreview.ts`, documents through `editors/richtext/headingCase.ts`. The heading a person is editing shows what they typed. Never do it in `messageTree`, which the message editor writes back.

**Code** has colours in every theme (forge 099-114): `theme/syntax.ts` names seven (`comment`, `keyword`, `string`, `number`, `type`, `name`, `variable`), which a shipped theme gives as `syntax` and a made one has worked out from its tokens by `syntaxOf`. None is red, which is what an error looks like, and all are 4.5:1 on what code is drawn on; `contrast.test.ts` holds them to both. Monaco takes them through `useMonacoTheme` (`monacoRules.ts`, without Monaco's own rules, whose strings are red), everything else with `codeColors(theme)`. An editor that is open changes with the theme. Shell scripts are read by `editors/code/shell.ts`, since Monaco's own reader takes the rest of a script for a string after one `\"`.

## Adding a theme to an app
```ts
contributeTheme({ id: 'morgan', source: 'forge', order: 40, title: 'Morgan', description: '…', tokens, syntax, tweak }, { layout, flow })
```
It is put on the three points `theme.app`, `theme.layout` and `theme.flow`. `tweak` is `ThemeOptions` merged over the derived ones, and `layout` and `flow` are variables over the derived ones. A font a theme names is loaded with `loadFont(id, () => import(…))`, only when a theme that uses it is drawn, and never from outside. A font only the `tweak` names is not known from the tokens: list it in the theme's `fonts`, or the computer's own font is drawn in its place. Hold every theme to `checkTheme` in a test (`contrast.test.ts` is the model): 4.5:1 for text, 3:1 for icons, large text and lines to follow. A theme that fails does not ship.

## Drawing
`ThemeHost` goes once around an app (`frontend/example/src/App.tsx`). It resolves the three choices (`resolve.ts`), waits for the fonts, gives MUI its theme and sets `data-mode`, `data-theme`, `data-layout-theme`, `data-flow-theme` and the variables on `<html>`. `ThemeHost` waits for the workspaces before it takes the setting, so a reload never shows another workspace's look first. The last theme drawn is remembered, by the tab for itself and by the browser for a new tab: `boot.ts`, put into `index.html` by the `foundation()` Vite plugin, colours the page before the bundle has loaded, and sign-in uses it, having no session.

Rules for anything that draws:

- **Never write a colour into a component**: use the palette, or `theme.look` (the tokens) for what draws outside MUI. `hardcoded.test.ts` fails otherwise, but for the files it lists with a reason.
- A canvas goes in `FlowSurface` and spreads `useFlowTheme()`. A Monaco editor uses `useMonacoTheme`. What is outside React reads `paintedLook()`.
- `ThemePreview` draws its children in one theme while the page around keeps its own.

## Choosing
Settings › Appearance › Theme (`ThemeSettings.tsx`) shows a card per theme, drawn in that theme; a click saves at once, for *This workspace* or as *My default*, by the switch above them. *Use my default* gives a workspace's choice back. The account menu's *Theme ▸* has the app themes, for the workspace the tab shows, and *More…* for the rest. In code, `chooseThemes(patch, place)` saves for the workspace unless told `user` or `tenant`.

*Try it on* (`themeStore.tryOn`) draws a theme without saving it, behind a bar in fixed colours with *Keep* and *Go back*. It goes back by itself after 30 seconds, so a theme nobody can read traps no one.

## Themes people make
`features/ui/themes`, forge 82g-1. A made theme is a definition on the `def` stream (target type `theme`, projection `ui.themes`), so it has undo, redo and Activity (scope `theme:<id>`).

| Command | Does |
|---|---|
| `theme.create {title, tokens}` | makes one, its maker's alone |
| `theme.set {tokens}` | changes the tokens given; `null` clears an optional one |
| `theme.rename {title}`, `theme.duplicate {of, title?}` | a copy of any made theme one sees is one's own |
| `theme.share {shared}` | offers it to the tenant: needs `config.write`, and a theme that can be read |
| `theme.delete`, `theme.restore` | hides it and brings it back; whoever had chosen it sees the default meanwhile |

Only its maker changes a theme. `themes.list` is live and gives a person's own and their tenant's shared ones. The browser puts them among the others as `custom:<id>` (`MadeThemes.tsx`). `themes.Check` is the same contrast check as the browser's, both held to `testdata/contrast.json`: on a theme of one's own a failing pair is reported, on a shared one refused.

A theme also travels as a file (`made.ts`, format `foundation.theme/1`), read in the browser and made with `theme.create`, which checks it.

`theme.propose {words?, colors?, tokens?}` is a live call running the editable built-in function graph `themePropose`: a model proposes tokens from a person's words, the main colours of their picture, or both. It writes nothing.

The point `theme.editor` is for the app's editor of these; Forge has one (`Themes.md` there). `theme/make.ts` is its arithmetic: `themeFromColor` makes a whole theme from one colour, and `makeReadable` moves whatever cannot be read to the nearest shade that can.

## Themes on public pages
Forge 82g-3. A landing page, an email design, a form, the shop and the business's invoices can take the look of a theme somebody made, so what customers see matches.

- **A page keeps a copy.** Its own look (`theme`, or Billing's one `brandColor`) is what its renderer reads, as before. Beside it, `themeFrom` says where the look came from: `{id, title, theme}`, `theme` being the copy as it was taken; `{}` is none. A theme that changes repaints nothing by itself, and what is published changes only when it is published again.
- **What a theme gives** is worked out in one place, `theme/pageLook.ts` in the browser, by look kind: `landing` (landing pages and the shop), `email`, `form` and `document`. A document is printed on white, so its one colour is the theme's accent, darkened until it can be read there. Fonts are named, never fetched: a visitor whose computer lacks one sees the next in its list.
- **Taking a changed theme** (`renewed`) replaces what still equals the copy and keeps every colour the person has changed on that page since.
- **`theme.pageLook`** is the control (`ServerUI.md` › *Changed in forge 82g-3*).
- **`themes.pages {theme}`** (`features/ui/themes/pages`) is the live query of the pages with a copy of a theme: only those the caller may change, whatever app they are of. A new kind of page is a line in its `Kinds`, a `themeFrom` field (json) on its type, and a look kind when none of the four fits.

Only themes people made are offered here. The shipped ones are for the app, and some bring fonts a visitor does not have.

## Words on somebody's colour
What is written on a colour that is not the theme's own (a person's initials on their colour) takes black or white by `textOn(fill)`, which measures both. An avatar without a colour is the theme's `quiet`. White on whatever colour a person was given could not be read on the light ones.
