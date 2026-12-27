import { useMemo } from 'react'
import { useQuery } from '../../live/useQuery.ts'
import { saveSetting } from '../../settings/save.ts'
import { useSetting } from '../../settings/configStore.ts'
import { guidesIn } from '../markdown/guides.ts'

const section = 'documentation' // features/kb/live/Documentation.go
const none: string[] = []

export interface Guides {
  others: string[] // the Volume's guides of applications that are not installed
  hidden: string[] // of them, those not shown: none when every guide is asked for
  every: boolean
  setEvery(on: boolean): Promise<void>
}

// Which guides of the documentation Volume at folder this person is shown
// (forge 170j-12), following installs and their setting
export function useGuides(folder: readonly string[]): Guides {
  const managed = folder[0] === 'managed'
  const { data } = useQuery<{ left: string[] }>(managed ? 'kb.documentation' : undefined)
  const every = useSetting<boolean>(section, 'everyApp') ?? false
  const at = folder.join('/')
  const others = useMemo(() => (managed && data ? guidesIn(data.left, at.split('/')) : none), [managed, data, at])
  return { others, hidden: every ? none : others, every, setEvery: (on) => saveSetting(section, { everyApp: on }) }
}
