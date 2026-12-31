import { createRequire } from 'node:module'
import { join, resolve } from 'node:path'
import type { Plugin } from 'vite'
import { themeBoot } from './src/theme/boot.ts'

// Backend routes, passed through to the server by the dev server
const routes = [
  'kb',
  'manuscript',
  'ai',
  'index',
  'extensions',
  'services',
  'config',
  'usage',
  'logs',
  'conversation',
  'retrieval',
  'chronicle',
  'cognition',
  'identity',
  'guest',
  'authz',
  'secrets',
  'bootstrap',
  'live',
  'ui',
  'reader',
  'sheets',
  'records',
  'apps',
  'collab',
  'connectors',
  'approvals',
  'nexus',
  'game',
  'forms',
]

// The Vite configuration every app built on common needs; an app with
// backend routes of its own names them in more (Forge: forge)
export function foundation(backend = 'http://localhost:8080', more: string[] = []): Plugin {
  return {
    name: 'foundation',
    // The version a release is built as (VITE_VERSION), read by a page that is
    // still open from the one before (src/maintenance/staleBuild.ts), and with
    // the time it was built by About (src/about/about.ts)
    transformIndexHtml: () => {
      const version = process.env.VITE_VERSION
      return [
        // The last theme's colours before the bundle loads (forge 82a)
        { tag: 'script', children: themeBoot, injectTo: 'head-prepend' as const },
        ...(version ? [{ tag: 'meta', attrs: { name: 'axiom-version', content: version }, injectTo: 'head' as const }, { tag: 'meta', attrs: { name: 'axiom-built', content: new Date().toISOString() }, injectTo: 'head' as const }] : []),
      ]
    },
    config: (config) => ({
      // y-monaco and the editor must share one Monaco and one Yjs; TipTap,
      // Milkdown and y-prosemirror one ProseMirror (forge 35b-1), whose
      // classes are checked with instanceof
      resolve: {
        dedupe: ['monaco-editor', 'yjs', 'prosemirror-model', 'prosemirror-state', 'prosemirror-view', 'prosemirror-transform'],
        alias: [
          {
            // y-monaco imports this path, which monaco-editor 0.57's exports map no longer allows.
            // Resolved from the app, not this file, so an app outside this workspace gets its own Monaco
            find: /^monaco-editor\/esm\/vs\/editor\/editor\.api\.js$/,
            replacement: createRequire(join(resolve(config.root ?? '.'), 'package.json')).resolve(
              'monaco-editor/editor/editor.api.js',
            ),
          },
        ],
      },
      server: {
        proxy: {
          ...Object.fromEntries(
            [...routes, ...more].map((route) => [`/api/v1/${route}`, { target: backend, ws: route === 'live' || route === 'guest' }]),
          ),
          // What a connected program asks (forge 077e-1), under the dev
          // server's own name
          '^/(mcp$|oauth/|\\.well-known/oauth-)': { target: backend, xfwd: true },
        },
      },
    }),
  }
}
