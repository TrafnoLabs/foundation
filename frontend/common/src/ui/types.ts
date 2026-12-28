// The server-described component tree and its patches (mirroring
// backend/features/ui: Node.go, Diff.go, Page.go)

export interface UiOn {
  handler: string
  // Values that are strings starting with "local." or "event." are filled in
  // from local state or the event's data when the event is sent
  payload?: Record<string, unknown>
}

export interface UiNode {
  type: string
  key: string
  props?: Record<string, unknown>
  // "state.*" and "query:*" are resolved by the server into props;
  // "local.*" by the browser
  bind?: Record<string, string>
  on?: Record<string, UiOn>
  children?: UiNode[]
  slots?: Record<string, UiNode[]>
  // A prefab instance's variant: its props are the variant's, under its own
  variant?: string
  // In a design session, the key path of the template node it was drawn
  // from (the Prefab Editor's Canvas selects by it); while an app is
  // inspected, its places (inspect/places.ts)
  src?: string
  // guide is the node's anchor name: it is drawn marked data-guide="ui:<guide>" (forge 170k-1)
  guide?: string
}

export interface UiPatch {
  op: 'replace' | 'insert' | 'remove' | 'move' | 'props'
  path: string[]
  node?: UiNode
  index?: number
  key?: string
  props?: Record<string, unknown>
}

export interface UiAction {
  // dryRun: a command a dry run did not send (name its type, id its
  // target, params its args)
  // share: the Share dialog on resource (a record's path, forge 07j)
  // close: this page's own tab (forge 099-083)
  type: 'toast' | 'navigate' | 'openEditor' | 'openLink' | 'focus' | 'download' | 'copy' | 'confirm' | 'rename' | 'dryRun' | 'share' | 'close'
  message?: string
  severity?: 'success' | 'info' | 'warning' | 'error'
  kind?: string
  id?: string
  name?: string
  helpText?: string
  params?: unknown
  // navigate: the app whose main tab the route opens in (an app's panel, forge 40f)
  app?: string
  page?: string
  path?: string[]
  url?: string
  text?: string
  fileName?: string
  handler?: string
  resource?: string
  // toast: a button labelled label posting payload to handler while it is
  // shown, for duration milliseconds (forge 07o)
  label?: string
  payload?: Record<string, unknown>
  duration?: number
}

export interface UiSubject {
  type: string
  id: string
  label: string
  object?: string // the presence object its viewers are in, "<type>.<id>"
  details?: Record<string, string> // more of what it shows, from the editor kind's subject details (forge 7p-6)
  route?: string // the app's page it is on, such as /project/42 (forge 97c-2)
}

// Applies one patch, copying only the nodes on its path, so unchanged
// subtrees keep their identity and React skips them
export function applyPatch(root: UiNode, patch: UiPatch): UiNode {
  const { op } = patch
  const path = patch.path ?? [] // the root's
  switch (op) {
    case 'replace':
      if (path.length === 0) return patch.node!
      return updateAt(root, path.slice(0, -1), (parent) => ({
        ...parent,
        children: (parent.children ?? []).map((c) => (c.key === path[path.length - 1] ? patch.node! : c)),
      }))
    case 'remove':
      return updateAt(root, path.slice(0, -1), (parent) => ({
        ...parent,
        children: (parent.children ?? []).filter((c) => c.key !== path[path.length - 1]),
      }))
    case 'insert':
      return updateAt(root, path, (parent) => {
        // A child already there under the key is replaced, never doubled:
        // a patch the tree already holds (a session resumed while its
        // patches were on their way) drew two of one node (forge 26d-4)
        const children = (parent.children ?? []).filter((c) => c.key !== patch.node!.key)
        children.splice(Math.min(patch.index ?? children.length, children.length), 0, patch.node!)
        return { ...parent, children }
      })
    case 'move':
      return updateAt(root, path, (parent) => {
        const children = [...(parent.children ?? [])]
        const from = children.findIndex((c) => c.key === patch.key)
        if (from < 0) return parent
        const [moved] = children.splice(from, 1)
        children.splice(patch.index ?? children.length, 0, moved)
        return { ...parent, children }
      })
    case 'props':
      return updateAt(root, path, (node) => {
        const props = { ...node.props }
        for (const [k, v] of Object.entries(patch.props ?? {})) {
          if (v === null) delete props[k]
          else props[k] = v
        }
        return { ...node, props }
      })
  }
  return root
}

function updateAt(node: UiNode, path: string[], fn: (node: UiNode) => UiNode): UiNode {
  if (path.length === 0) return fn(node)
  const [key, ...rest] = path
  let found = false
  const children = (node.children ?? []).map((c) => {
    if (c.key !== key) return c
    found = true
    return updateAt(c, rest, fn)
  })
  return found ? { ...node, children } : node
}
