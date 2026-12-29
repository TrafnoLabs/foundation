// Shell scripts in Monaco (forge 099-114), in place of its own reading of
// them, which knows no escapes: after one \" it took the rest of a script for
// a string. This one follows quotes, $(…), ${…}, $((…)), `…`, here documents
// and case … esac as deep as they go. Pure: shell.test.ts reads with it.

import type { languages } from 'monaco-editor'

type Rules = languages.IMonarchLanguageRule[]

const expansions: Rules = [
  [/\$\(\(/, 'delimiter', '@arithmetic'],
  [/\$\(/, 'delimiter', '@command'],
  [/`/, 'delimiter', '@backticks'],
  [/\$(?:\w+|[*@#?$!-])/, 'variable'],
]
// Between quotes a ' in ${…} is only a letter, but for the pattern after # % or /
const quotedBrace: Rules = [[/\$\{/, 'variable', '@quotedBrace']]
const brace: Rules = [[/\$\{/, 'variable', '@brace']]
const inBrace: Rules = [
  [/\}/, 'variable', '@pop'],
  [/\\./, 'string.escape'],
  [/"/, 'string', '@double'],
  ...expansions,
]
const heredocEnd = (next: Rules): Rules => [
  // The word that ends it, alone on its line
  [/^\s*([\w-]+)\s*$/, { cases: { '$1==$S2': { token: 'string.heredoc', next: '@pop' }, '@default': 'string' } }],
  ...next,
]

export const shell: languages.IMonarchLanguage = {
  defaultToken: '',
  tokenPostfix: '.shell',
  includeLF: true,
  brackets: [
    { token: 'delimiter.bracket', open: '{', close: '}' },
    { token: 'delimiter.parenthesis', open: '(', close: ')' },
    { token: 'delimiter.square', open: '[', close: ']' },
  ],
  keywords: ['if', 'then', 'else', 'elif', 'fi', 'for', 'while', 'until', 'do', 'done', 'case', 'esac', 'in', 'select', 'function', 'time', 'return', 'exit', 'break', 'continue', 'local', 'export', 'readonly', 'declare', 'unset'],
  builtins: ['alias', 'cd', 'command', 'echo', 'eval', 'exec', 'getopts', 'kill', 'mapfile', 'popd', 'printf', 'pushd', 'read', 'set', 'shift', 'shopt', 'source', 'test', 'trap', 'type', 'ulimit', 'umask', 'wait'],
  tokenizer: {
    root: [{ include: '@code' }],
    code: [
      [/^#!.*/, 'metatag'],
      [/^#.*/, 'comment'],
      [/(\s+)(#.*)/, ['white', 'comment']],
      [/([;&|(])(#.*)/, ['delimiter', 'comment']],
      [/(\s+)(--?[A-Za-z][\w-]*)/, ['white', 'attribute.name']],
      [/\s+/, 'white'],
      [/\\./, 'string.escape'],
      [/<<</, 'delimiter'],
      [/(<<-?)(\s*)(['"\\])([\w-]+)(['"]?)/, ['delimiter', 'white', 'string.heredoc', 'string.heredoc', { token: 'string.heredoc', next: '@heredocRaw.$4' }]],
      [/(<<-?)(\s*)([\w-]+)/, ['delimiter', 'white', { token: 'string.heredoc', next: '@heredocLine.$3' }]],
      [/\$'/, 'string', '@escaped'],
      [/\$?"/, 'string', '@double'],
      [/'/, 'string', '@single'],
      ...expansions,
      ...brace,
      [/\(\(/, 'delimiter', '@arithmetic'],
      [/\(/, 'delimiter.parenthesis', '@parens'],
      [/case(?=\s.*\sin\b)/, 'keyword', '@case'],
      [/[\w-]+(?=\s*\(\s*\))/, 'function'],
      [/[A-Za-z_]\w*(?=(?:\[[^\]]*\])?\+?=)/, 'variable'],
      [/\d+(?=[\s;&|)<>])/, 'number'],
      [/[\w./:@%+~^,*?!-][^\s'"`$\\()|&;<>{}[\]=]*/, { cases: { '@keywords': 'keyword', '@builtins': 'function', '@default': '' } }],
      [/[{}[\]]/, '@brackets'],
      [/[;&|<>=]+/, 'delimiter'],
    ],
    parens: [[/\)/, 'delimiter.parenthesis', '@pop'], { include: '@code' }],
    command: [[/\)/, 'delimiter', '@pop'], { include: '@code' }],
    backticks: [[/`/, 'delimiter', '@pop'], { include: '@code' }],
    // The ) after a pattern closes nothing
    case: [[/esac\b/, 'keyword', '@pop'], [/\)/, 'delimiter'], { include: '@code' }],
    arithmetic: [
      [/\)\)/, 'delimiter', '@pop'],
      [/\(/, 'delimiter', '@arithmeticParens'],
      { include: '@sum' },
    ],
    arithmeticParens: [[/\)/, 'delimiter', '@pop'], [/\(/, 'delimiter', '@arithmeticParens'], { include: '@sum' }],
    sum: [
      ...expansions,
      ...brace,
      [/"/, 'string', '@double'],
      [/0[xX][\da-fA-F]+|\d+/, 'number'],
      [/[A-Za-z_]\w*/, 'variable'],
      [/\s+/, 'white'],
      [/[^\w\s$()"`]+/, 'operator'],
    ],
    single: [[/[^']+/, 'string'], [/'/, 'string', '@pop']],
    escaped: [[/[^\\']+/, 'string'], [/\\./, 'string.escape'], [/'/, 'string', '@pop']],
    double: [
      [/[^\\"$`]+/, 'string'],
      [/\\[\\"$`]/, 'string.escape'],
      ...expansions,
      ...quotedBrace,
      [/"/, 'string', '@pop'],
      [/[\\$]/, 'string'],
    ],
    brace: [...inBrace, ...brace, [/'/, 'string', '@single'], [/[^}\\"'$`]+/, 'variable']],
    quotedBrace: [...inBrace, ...quotedBrace, [/([#%/])(')/, ['variable', { token: 'string', next: '@single' }]], [/[^}\\"$`#%/]+/, 'variable'], [/[#%/$]/, 'variable']],
    // What is left of the line a here document starts on is still code
    heredocLine: [[/\n/, { token: '', switchTo: '@heredoc.$S2' }], { include: '@code' }],
    heredocRaw: [[/\n/, { token: '', switchTo: '@heredocPlain.$S2' }], { include: '@code' }],
    heredoc: heredocEnd([[/[^\\$`]+/, 'string'], [/\\[\\$`]/, 'string.escape'], ...expansions, ...quotedBrace, [/[\\$]/, 'string']]),
    heredocPlain: heredocEnd([[/.+/, 'string'], [/\n/, 'string']]),
  },
}
