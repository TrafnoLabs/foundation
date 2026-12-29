// Which colour each word of code takes in Monaco: the names its tokenizers
// give, by their first part (string.escape is a string unless it is here).
// Pure, so that a test can hold it to every theme.

import type { SyntaxColors } from './syntax.ts'

export interface Rule {
  token: string
  foreground: string // without its #
  fontStyle?: string
}

export function monacoRules(c: SyntaxColors, text: string, quiet: string): Rule[] {
  const of = (color: string, ...tokens: string[]): Rule[] => tokens.map((token) => ({ token, foreground: color.slice(1) }))
  return [
    ...of(text, '', 'identifier', 'white'),
    { token: 'comment', foreground: c.comment.slice(1), fontStyle: 'italic' },
    ...of(c.comment, 'metatag'),
    ...of(c.keyword, 'keyword', 'tag'),
    ...of(c.string, 'string', 'regexp', 'attribute.value'),
    ...of(c.number, 'number', 'constant', 'string.escape'),
    ...of(c.type, 'type', 'attribute.name', 'annotation', 'namespace'),
    ...of(c.name, 'function', 'predefined'),
    ...of(c.variable, 'variable', 'string.key', 'string.link'),
    ...of(quiet, 'delimiter', 'operator'),
    // A heading and the marks of Markdown, which has no keywords of its own
    { token: 'keyword.md', foreground: c.keyword.slice(1), fontStyle: 'bold' },
    { token: 'strong', foreground: text.slice(1), fontStyle: 'bold' },
    { token: 'emphasis', foreground: text.slice(1), fontStyle: 'italic' },
  ]
}
