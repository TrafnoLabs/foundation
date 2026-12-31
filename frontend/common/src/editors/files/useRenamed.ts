import { useEffect, useRef } from 'react'
import type { EditableObject, EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { fileRenamed } from './used.ts'

// Gives a file's open tab its new name and path once somebody renamed it
// (forge 89n); made makes the tab's object for a path
export function useRenamed(registry: EditorRegistry, object: { path: readonly string[] }, type: string, name: string | undefined, made: (path: readonly string[]) => EditableObject) {
  const make = useRef(made)
  useEffect(() => {
    make.current = made
  })
  const { path } = object
  useEffect(() => {
    if (!name || name === path.at(-1)) return
    fileRenamed(path, type, name)
    registry.update(make.current([...path.slice(0, -1), name]))
  }, [registry, path, type, name])
}
