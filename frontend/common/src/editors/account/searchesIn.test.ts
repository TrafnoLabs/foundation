import assert from 'node:assert/strict'
import test from 'node:test'
import { searchesIn } from './searchesIn.ts'

const at = (id: string, name: string, knowledge: boolean) => ({ id, name, knowledge })

test('a tenant that allows it is enough, whichever the program starts in', () => {
  const both = [at('1', 'Home', true), at('2', 'Studio', false)]
  assert.deepEqual(searchesIn(both, '2'), {
    any: true,
    text: 'It may search in Home. Studio, where it starts, does not let programs search, so name the tenant when you ask.',
  })
  assert.equal(searchesIn(both, '1').text, 'It may search in Home.')
  assert.equal(searchesIn([at('1', 'A', true), at('2', 'B', true), at('3', 'C', true)], '1').text, 'It may search in A, B and C.')
})

test('with none it says who can allow it', () => {
  assert.match(searchesIn([at('2', 'Studio', false)], '2').text, /^Studio does not let programs search/)
  assert.match(searchesIn([at('1', 'Home', false), at('2', 'Studio', false)], '2').text, /^None of your tenants/)
})
