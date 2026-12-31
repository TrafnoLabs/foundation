import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildOf, copyright, details, versionText } from './about.ts'

const page = (head: Record<string, string>) => ({
  querySelector: (s: string) => {
    const content = head[/name="([^"]+)"/.exec(s)?.[1] ?? '']
    return content === undefined ? null : { getAttribute: () => content }
  },
})

test('a release says its version, when it was made and that year', () => {
  const build = buildOf(page({ 'axiom-version': '0.7.0', 'axiom-built': '2027-01-20T15:00:00.000Z' }))
  assert.equal(versionText(build), '0.7.0')
  assert.equal(copyright(build, new Date('2029-06-01T12:00:00Z')), '© 2027 Trafno Labs')
  assert.equal(
    details(build, 'https://axiom.example', 'Firefox'),
    'Axiom: 0.7.0\nReleased: 2027-01-20T15:00:00.000Z\nServer: https://axiom.example\nBrowser: Firefox',
  )
})

test('a build made outside a release says so', () => {
  const build = buildOf(page({}))
  assert.equal(build.built, undefined)
  assert.equal(versionText(build), 'Development version')
  assert.equal(copyright(build, new Date('2027-06-01T12:00:00Z')), '© 2027 Trafno Labs')
  assert.equal(details(build, 's', 'b'), 'Axiom: Development version\nServer: s\nBrowser: b')
})
