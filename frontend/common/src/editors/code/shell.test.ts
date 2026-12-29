import assert from 'node:assert/strict'
import { test } from 'node:test'
import { shell } from './shell.ts'

// Monaco's own reader, without its editor, which needs a browser
const monarch = new URL('../../../../node_modules/monaco-editor/esm/vs/editor/standalone/common/monarch/', import.meta.url)
const { compile } = await import(new URL('monarchCompile.js', monarch).href)
const { MonarchTokenizer } = await import(new URL('monarchLexer.js', monarch).href)
const setting = { getValue: () => 20000, onDidChangeConfiguration: () => ({ dispose() {} }) }
const reader = new MonarchTokenizer({}, {}, 'shell', compile('shell', shell), setting)

// Each line's words with what they were taken for, spaces left out
function read(text: string): [string, string][][] {
  let state = reader.getInitialState()
  return text.split('\n').map((line) => {
    const r = reader.tokenize(line, true, state)
    state = r.endState
    return r.tokens
      .map((t: { offset: number; type: string }, i: number): [string, string] => [line.slice(t.offset, r.tokens[i + 1]?.offset).trim(), t.type.replace(/\.shell$/, '')])
      .filter(([word]: [string, string]) => word)
  })
}
// The script reads on as code: its last line is what it is
const readsOn = (script: string) => assert.deepEqual(read(`${script}\n# end`).at(-1), [['# end', 'comment']], script)

test('an escaped quote does not end a string', () => {
  assert.deepEqual(read('say "a \\"b\\" c" # note'), [[['say', ''], ['"a', 'string'], ['\\"', 'string.escape'], ['b', 'string'], ['\\"', 'string.escape'], ['c"', 'string'], ['# note', 'comment']]])
})

test('code goes on after quotes, commands and expansions in each other', () => {
  for (const script of [
    `x="$(find "$dir/a" -name "*.js" | wc -l)"`,
    `x="$(echo "$(echo ")")")"`,
    `y="\${a:-"b"}" z=\${a:-'}'} w="\${a:-it's}"`,
    `v="\${line%'"'}" u=\${v//\\'/}`,
    `n=$(( (a + 2) * $(wc -l <f) )) && (( n > 3 ))`,
    `k=\${#part[@]} && echo $# $? $$ "$"`,
    "d=`date +%s` e=\"`echo \\\"a\\\"`\"",
    `jq '{a: "it is", b: ($x | todate)}' "$f" >"$g"`,
    `printf $'it\\'s\\n' "costs $5" \\" \\'`,
    `x=$(case "$1" in a|b) echo 1 ;; (c) echo 2 ;; esac)`,
    `[[ "$a" =~ ^(x|y)$ ]] || fail "no"`,
    `f() { (cd "$d" && run); }`,
  ]) readsOn(script)
})

test('a string may take several lines', () => {
  assert.deepEqual(read(`a '{x: 1,\n  y: "2"}' b`)[1], [[`y: "2"}'`, 'string'], ['b', '']])
})

test('here documents end at their word', () => {
  const lines = read('cat <<EOF | sort >"$f"\nit\'s $name EOF\nEOF\ndone')
  assert.deepEqual(lines[0].at(-1), ['"', 'string'])
  assert.deepEqual(lines[1], [["it's", 'string'], ['$name', 'variable'], ['EOF', 'string']])
  assert.deepEqual(lines[3], [['done', 'keyword']])
  assert.deepEqual(read(`cat <<'EOF'\n$(not "run\nEOF\ndone`).slice(1), [[['$(not "run', 'string']], [['EOF', 'string.heredoc']], [['done', 'keyword']]])
  assert.deepEqual(read('cat <<-END\n\n\tEND\ndone').at(-1), [['done', 'keyword']])
  readsOn('x=$(cat <<EOF\na )\nEOF\n)')
})

test('a # inside a word starts no comment', () => {
  assert.deepEqual(read('a#b c # d').flat(), [['a#b', ''], ['c', ''], ['# d', 'comment']])
})

test('words by what they are', () => {
  assert.deepEqual(read('if x --all 12; then total=5; fi').flat().map(([, t]) => t), ['keyword', '', 'attribute.name', 'number', 'delimiter', 'keyword', 'variable', 'delimiter', 'number', 'delimiter', 'keyword'])
})
