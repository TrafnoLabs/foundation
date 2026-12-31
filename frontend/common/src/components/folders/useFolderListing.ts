import { useCallback, useEffect, useState } from 'react'
import { useQuery } from '../../live/index.ts'
import { Volume, type ListFolderResponse } from '../../services/Volume.ts'

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

// Lists the folder at path (folders from the knowledge base root), reloading
// when the path changes, after each run, and when anybody changes the folder
export function useFolderListing(path: readonly string[]) {
  const [listing, setListing] = useState<ListFolderResponse & { of: string }>()
  const [error, setError] = useState<string>()
  const [reload, setReload] = useState(0)
  const key = JSON.stringify(path)
  // Another text whenever what the folder holds changes (forge 84b-2)
  const state = useQuery<{ state?: string }>('kb.folder', { path }).data?.state

  const refresh = useCallback(() => setReload((n) => n + 1), [])

  useEffect(() => {
    let current = true
    Volume.listFolder({ path: { folders: JSON.parse(key) as string[] } })
      .then((response) => current && setListing({ ...response, of: key }))
      .catch((err: unknown) => current && setError(errorMessage(err)))
    return () => {
      current = false
    }
  }, [key, reload, state])

  // Runs an operation, shows its error if it fails, then reloads the listing
  const run = useCallback(
    async (operation: () => Promise<unknown>) => {
      setError(undefined)
      try {
        await operation()
      } catch (err) {
        setError(errorMessage(err))
      }
      refresh()
    },
    [refresh],
  )

  return {
    folders: listing?.folders ?? [],
    files: listing?.files ?? [],
    readOnly: listing?.readOnly ?? false,
    writes: listing?.writes ?? false,
    closed: listing?.closed ?? false,
    scans: listing?.scans,
    loading: listing?.of !== key && !error, // what is given is still the folder before
    error,
    clearError: () => setError(undefined),
    refresh,
    run,
  }
}
