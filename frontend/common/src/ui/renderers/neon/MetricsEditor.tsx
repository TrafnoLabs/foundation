import '../../../editors/markdown/source/monacoSetup.ts'
import { useEffect, useRef, useState } from 'react'
import Editor, { type OnMount } from '@monaco-editor/react'
import * as monaco from 'monaco-editor'
import { languageId, markProblem, provideNames, registerMetricsQL, type Names } from './metricsql.ts'
import { useMonacoTheme } from '../../../theme/useMonacoTheme.ts'

type MonacoEditor = Parameters<OnMount>[0]

let nextModel = 1

// A MetricsQL expression in Monaco (forge 72c-2); Ctrl+Enter runs it
export default function MetricsEditor({ value, onChange, onRun, problem, names }: { value: string; onChange: (value: string) => void; onRun: () => void; problem?: { message: string; position?: number }; names: Names }) {
  const theme = useMonacoTheme()
  const [editor, setEditor] = useState<MonacoEditor>()
  const [path] = useState(() => `inmemory://metrics/expression-${nextModel++}.metricsql`)
  const latest = useRef({ onRun, names })
  latest.current = { onRun, names }
  registerMetricsQL()

  useEffect(() => {
    const model = editor?.getModel()
    if (!editor || !model) return
    editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => latest.current.onRun())
    return provideNames(model, { metrics: () => latest.current.names.metrics(), values: (m, l) => latest.current.names.values(m, l) })
  }, [editor])

  useEffect(() => {
    const model = editor?.getModel()
    if (model) markProblem(model, problem)
  }, [editor, problem])

  return (
    <Editor height={72} language={languageId} path={path} value={value} onChange={(text) => onChange(text ?? '')} onMount={setEditor} theme={theme}
      options={{
        wordWrap: 'on', minimap: { enabled: false }, lineNumbers: 'off', folding: false, glyphMargin: false, lineDecorationsWidth: 4, scrollBeyondLastLine: false, automaticLayout: true,
        fontSize: 13, renderLineHighlight: 'none', overviewRulerLanes: 0, fixedOverflowWidgets: true, acceptSuggestionOnCommitCharacter: false, ariaLabel: 'Expression (MetricsQL)',
      }} />
  )
}
